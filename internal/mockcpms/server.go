// Package mockcpms is a small OCPP 1.6J Central System used for demos, the
// project's own end-to-end tests and as a reference target. Its behaviour can
// be degraded on purpose (slow responses, errors, dropped answers, rejecting
// reconnects) to show how the platform detects regressions.
package mockcpms

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/dbqm45/ev-testing/internal/ocpp"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
)

// Options configure the Central System.
type Options struct {
	HeartbeatInterval int           // seconds, returned in BootNotification.conf
	PingInterval      time.Duration // WebSocket ping interval (0 = 30s)
	BootStatus        string        // Accepted (default), Pending or Rejected

	Latency   time.Duration            // added to every response
	Slow      map[string]time.Duration // extra latency per action
	ErrorRate map[string]float64       // answer with InternalError (0..1, "*" = all)
	DropRate  map[string]float64       // never answer (0..1, "*" = all)

	// RejectDuplicate refuses a new connection while an old one with the same
	// charge point id is still registered (HTTP 409) instead of replacing it,
	// a common bug after silent network loss.
	RejectDuplicate bool
	// MaxConnections limits concurrent charge points (0 = unlimited).
	MaxConnections int
	// Lenient disables payload validation.
	Lenient bool

	Logger *slog.Logger
}

// Server is the mock Central System.
type Server struct {
	opts     Options
	upgrader websocket.Upgrader
	txSeq    atomic.Int64
	msgIn    atomic.Int64
	msgOut   atomic.Int64
	rejected atomic.Int64

	mu       sync.Mutex
	sessions map[string]*session
	txs      map[int]*txInfo
}

type txInfo struct {
	ID          int       `json:"transaction_id"`
	ChargerID   string    `json:"charger_id"`
	ConnectorID int       `json:"connector_id"`
	IDTag       string    `json:"id_tag"`
	MeterStart  int       `json:"meter_start"`
	LastMeterWh int       `json:"last_meter_wh"`
	Started     time.Time `json:"started"`
}

type session struct {
	id        string
	srv       *Server
	ws        *websocket.Conn
	writeMu   sync.Mutex
	seq       atomic.Int64
	pendMu    sync.Mutex
	pending   map[string]chan *ocpp.Message
	connected time.Time

	mu         sync.Mutex
	vendor     string
	model      string
	firmware   string
	booted     bool
	lastSeen   time.Time
	connectors map[int]string
}

// New creates a server.
func New(opts Options) *Server {
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = 60
	}
	if opts.PingInterval <= 0 {
		opts.PingInterval = 30 * time.Second
	}
	if opts.BootStatus == "" {
		opts.BootStatus = v16.RegistrationAccepted
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	s := &Server{opts: opts, sessions: map[string]*session{}, txs: map[int]*txInfo{}}
	s.upgrader = websocket.Upgrader{
		Subprotocols:    []string{v16.Protocol},
		CheckOrigin:     func(*http.Request) bool { return true },
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
	}
	return s
}

// Handler returns the HTTP handler serving OCPP (any path ending with the
// charge point id, e.g. /ocpp/CP001), the REST API and /metrics.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /api/chargers", s.handleList)
	mux.HandleFunc("GET /api/transactions", s.handleTransactions)
	mux.HandleFunc("POST /api/chargers/{id}/{command}", s.handleCommand)
	mux.HandleFunc("/", s.handleOCPP)
	return mux
}

// ListenAndServe serves on addr until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	hs := &http.Server{Addr: addr, Handler: s.Handler()}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
		s.closeAll()
	}()
	err := hs.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (s *Server) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ss := range s.sessions {
		ss.ws.Close()
	}
}

// Connected returns the number of connected charge points.
func (s *Server) Connected() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

func (s *Server) handleOCPP(w http.ResponseWriter, r *http.Request) {
	if !websocket.IsWebSocketUpgrade(r) {
		http.Error(w, "OCPP endpoint: WebSocket upgrade required", http.StatusUpgradeRequired)
		return
	}
	id := path.Base(strings.TrimSuffix(r.URL.Path, "/"))
	if id == "" || id == "/" || id == "." {
		http.Error(w, "missing charge point id", http.StatusNotFound)
		return
	}
	s.mu.Lock()
	old := s.sessions[id]
	full := s.opts.MaxConnections > 0 && len(s.sessions) >= s.opts.MaxConnections && old == nil
	s.mu.Unlock()
	if full {
		s.rejected.Add(1)
		http.Error(w, "too many connections", http.StatusServiceUnavailable)
		return
	}
	if old != nil && s.opts.RejectDuplicate {
		s.rejected.Add(1)
		s.opts.Logger.Info("rejecting duplicate connection", "id", id)
		http.Error(w, "charge point already connected", http.StatusConflict)
		return
	}
	ws, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ss := &session{id: id, srv: s, ws: ws, pending: map[string]chan *ocpp.Message{}, connected: time.Now(),
		lastSeen: time.Now(), connectors: map[int]string{}}
	s.mu.Lock()
	if prev := s.sessions[id]; prev != nil {
		prev.ws.Close() // the newest connection wins
	}
	s.sessions[id] = ss
	s.mu.Unlock()
	s.opts.Logger.Debug("charge point connected", "id", id)
	ss.serve()
	s.mu.Lock()
	if s.sessions[id] == ss {
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	s.opts.Logger.Debug("charge point disconnected", "id", id)
}

func (ss *session) serve() {
	defer ss.ws.Close()
	timeout := 3*ss.srv.opts.PingInterval + 5*time.Second
	_ = ss.ws.SetReadDeadline(time.Now().Add(timeout))
	ss.ws.SetPongHandler(func(string) error { return ss.ws.SetReadDeadline(time.Now().Add(timeout)) })
	ss.ws.SetPingHandler(func(data string) error {
		_ = ss.ws.SetReadDeadline(time.Now().Add(timeout))
		return ss.ws.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(5*time.Second))
	})
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(ss.srv.opts.PingInterval)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if ss.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
					ss.ws.Close()
					return
				}
			}
		}
	}()
	for {
		_, data, err := ss.ws.ReadMessage()
		if err != nil {
			ss.failPending()
			return
		}
		_ = ss.ws.SetReadDeadline(time.Now().Add(timeout))
		ss.srv.msgIn.Add(1)
		ss.mu.Lock()
		ss.lastSeen = time.Now()
		ss.mu.Unlock()
		msg, err := ocpp.Parse(data)
		if err != nil {
			if msg != nil && msg.ID != "" {
				ss.send(ocpp.Error(msg.ID, ocpp.ErrFormationViolation, err.Error()))
			} else {
				ss.send(ocpp.Error("-1", ocpp.ErrProtocolError, err.Error()))
			}
			continue
		}
		switch msg.Type {
		case ocpp.TypeCall:
			go ss.handle(msg)
		default:
			ss.pendMu.Lock()
			ch := ss.pending[msg.ID]
			ss.pendMu.Unlock()
			if ch != nil {
				ch <- msg
			}
		}
	}
}

func (ss *session) send(frame []byte, err error) {
	if err != nil {
		return
	}
	ss.writeMu.Lock()
	defer ss.writeMu.Unlock()
	_ = ss.ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if ss.ws.WriteMessage(websocket.TextMessage, frame) == nil {
		ss.srv.msgOut.Add(1)
	}
}

func (ss *session) failPending() {
	ss.pendMu.Lock()
	defer ss.pendMu.Unlock()
	for id, ch := range ss.pending {
		close(ch)
		delete(ss.pending, id)
	}
}

func rate(m map[string]float64, action string) float64 {
	if v, ok := m[action]; ok {
		return v
	}
	return m["*"]
}

func (ss *session) handle(msg *ocpp.Message) {
	o := ss.srv.opts
	if d := o.Latency + o.Slow[msg.Action] + o.Slow["*"]; d > 0 {
		time.Sleep(d)
	}
	if r := rate(o.DropRate, msg.Action); r > 0 && rand.Float64() < r {
		return
	}
	if r := rate(o.ErrorRate, msg.Action); r > 0 && rand.Float64() < r {
		ss.send(ocpp.Error(msg.ID, ocpp.ErrInternalError, "injected failure"))
		return
	}
	required, known := v16.Required[msg.Action]
	if !known {
		ss.send(ocpp.Error(msg.ID, ocpp.ErrNotImplemented, "unknown action "+msg.Action))
		return
	}
	if !o.Lenient {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(msg.Payload, &fields); err != nil {
			ss.send(ocpp.Error(msg.ID, ocpp.ErrFormationViolation, "payload is not an object"))
			return
		}
		for _, f := range required {
			if _, ok := fields[f]; !ok {
				ss.send(ocpp.Error(msg.ID, ocpp.ErrOccurenceConstraintViolation, "missing required field "+f))
				return
			}
		}
	}
	resp, cerr := ss.dispatch(msg)
	if cerr != nil {
		ss.send(ocpp.Error(msg.ID, cerr.Code, cerr.Description))
		return
	}
	ss.send(ocpp.Result(msg.ID, resp))
}

func tagStatus(tag string) string {
	switch {
	case strings.HasPrefix(tag, "INVALID"):
		return v16.AuthInvalid
	case strings.HasPrefix(tag, "BLOCKED"):
		return v16.AuthBlocked
	case strings.HasPrefix(tag, "EXPIRED"):
		return v16.AuthExpired
	}
	return v16.AuthAccepted
}

func (ss *session) dispatch(msg *ocpp.Message) (any, *ocpp.CallError) {
	s := ss.srv
	decode := func(v any) *ocpp.CallError {
		if err := json.Unmarshal(msg.Payload, v); err != nil {
			return &ocpp.CallError{Code: ocpp.ErrTypeConstraintViolation, Description: err.Error()}
		}
		return nil
	}
	now := time.Now().UTC()
	switch msg.Action {
	case "BootNotification":
		var req v16.BootNotificationReq
		if e := decode(&req); e != nil {
			return nil, e
		}
		ss.mu.Lock()
		ss.vendor, ss.model, ss.firmware = req.ChargePointVendor, req.ChargePointModel, req.FirmwareVersion
		ss.booted = s.opts.BootStatus == v16.RegistrationAccepted
		ss.mu.Unlock()
		return v16.BootNotificationConf{Status: s.opts.BootStatus, CurrentTime: now, Interval: s.opts.HeartbeatInterval}, nil
	case "Heartbeat":
		return v16.HeartbeatConf{CurrentTime: now}, nil
	case "Authorize":
		var req v16.AuthorizeReq
		if e := decode(&req); e != nil {
			return nil, e
		}
		return v16.AuthorizeConf{IdTagInfo: v16.IdTagInfo{Status: tagStatus(req.IdTag)}}, nil
	case "StartTransaction":
		var req v16.StartTransactionReq
		if e := decode(&req); e != nil {
			return nil, e
		}
		id := int(s.txSeq.Add(1))
		status := tagStatus(req.IdTag)
		if status == v16.AuthAccepted {
			s.mu.Lock()
			s.txs[id] = &txInfo{ID: id, ChargerID: ss.id, ConnectorID: req.ConnectorId, IDTag: req.IdTag,
				MeterStart: req.MeterStart, LastMeterWh: req.MeterStart, Started: req.Timestamp}
			s.mu.Unlock()
		}
		return v16.StartTransactionConf{TransactionId: id, IdTagInfo: v16.IdTagInfo{Status: status}}, nil
	case "StopTransaction":
		var req v16.StopTransactionReq
		if e := decode(&req); e != nil {
			return nil, e
		}
		s.mu.Lock()
		delete(s.txs, req.TransactionId)
		s.mu.Unlock()
		return v16.StopTransactionConf{IdTagInfo: &v16.IdTagInfo{Status: v16.AuthAccepted}}, nil
	case "MeterValues":
		var req v16.MeterValuesReq
		if e := decode(&req); e != nil {
			return nil, e
		}
		if req.TransactionId != nil {
			s.mu.Lock()
			if tx := s.txs[*req.TransactionId]; tx != nil {
				for _, mv := range req.MeterValue {
					for _, sv := range mv.SampledValue {
						if sv.Measurand == "Energy.Active.Import.Register" {
							fmt.Sscan(sv.Value, &tx.LastMeterWh)
						}
					}
				}
			}
			s.mu.Unlock()
		}
		return v16.MeterValuesConf{}, nil
	case "StatusNotification":
		var req v16.StatusNotificationReq
		if e := decode(&req); e != nil {
			return nil, e
		}
		ss.mu.Lock()
		ss.connectors[req.ConnectorId] = req.Status
		ss.mu.Unlock()
		return v16.StatusNotificationConf{}, nil
	case "DataTransfer":
		return v16.DataTransferConf{Status: "Accepted"}, nil
	default: // DiagnosticsStatusNotification, FirmwareStatusNotification
		return struct{}{}, nil
	}
}

// Call sends a Central System initiated request to a charge point.
func (s *Server) Call(ctx context.Context, chargerID, action string, payload any) (json.RawMessage, error) {
	s.mu.Lock()
	ss := s.sessions[chargerID]
	s.mu.Unlock()
	if ss == nil {
		return nil, errNotConnected
	}
	id := fmt.Sprintf("cpms-%d", ss.seq.Add(1))
	ch := make(chan *ocpp.Message, 1)
	ss.pendMu.Lock()
	ss.pending[id] = ch
	ss.pendMu.Unlock()
	defer func() {
		ss.pendMu.Lock()
		delete(ss.pending, id)
		ss.pendMu.Unlock()
	}()
	ss.send(ocpp.Call(id, action, payload))
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case msg, ok := <-ch:
		if !ok {
			return nil, errNotConnected
		}
		if msg.Type == ocpp.TypeCallError {
			return nil, &ocpp.CallError{Code: msg.ErrorCode, Description: msg.ErrorDescription}
		}
		return msg.Payload, nil
	case <-ctx.Done():
		return nil, errTimeout
	}
}

var (
	errNotConnected = fmt.Errorf("charge point not connected")
	errTimeout      = fmt.Errorf("charge point did not answer")
)

// ChargerInfo is returned by the REST API.
type ChargerInfo struct {
	ID         string         `json:"id"`
	Vendor     string         `json:"vendor"`
	Model      string         `json:"model"`
	Firmware   string         `json:"firmware"`
	Booted     bool           `json:"booted"`
	Connected  time.Time      `json:"connected_at"`
	LastSeen   time.Time      `json:"last_seen"`
	Connectors map[int]string `json:"connectors"`
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	out := make([]ChargerInfo, 0, len(s.sessions))
	for _, ss := range s.sessions {
		ss.mu.Lock()
		conns := map[int]string{}
		for k, v := range ss.connectors {
			conns[k] = v
		}
		out = append(out, ChargerInfo{ID: ss.id, Vendor: ss.vendor, Model: ss.model, Firmware: ss.firmware,
			Booted: ss.booted, Connected: ss.connected, LastSeen: ss.lastSeen, Connectors: conns})
		ss.mu.Unlock()
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTransactions(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	out := make([]*txInfo, 0, len(s.txs))
	for _, tx := range s.txs {
		out = append(out, tx)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, http.StatusOK, out)
}

// handleCommand implements POST /api/chargers/{id}/{command} with commands
// remote-start, remote-stop, reset, unlock, charging-profile,
// clear-charging-profile, trigger, configuration and availability.
func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	id, command := r.PathValue("id"), r.PathValue("command")
	var body struct {
		ConnectorID   int     `json:"connectorId"`
		IDTag         string  `json:"idTag"`
		TransactionID int     `json:"transactionId"`
		Type          string  `json:"type"`
		LimitW        float64 `json:"limitW"`
		Message       string  `json:"message"`
		Key           string  `json:"key"`
		Value         string  `json:"value"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	var action string
	var payload any
	switch command {
	case "remote-start":
		if body.IDTag == "" {
			body.IDTag = "REMOTE-" + id
		}
		req := v16.RemoteStartTransactionReq{IdTag: body.IDTag}
		if body.ConnectorID > 0 {
			req.ConnectorId = &body.ConnectorID
		}
		action, payload = "RemoteStartTransaction", req
	case "remote-stop":
		if body.TransactionID == 0 {
			s.mu.Lock()
			for _, tx := range s.txs {
				if tx.ChargerID == id && (body.ConnectorID == 0 || tx.ConnectorID == body.ConnectorID) {
					body.TransactionID = tx.ID
					break
				}
			}
			s.mu.Unlock()
		}
		if body.TransactionID == 0 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "no active transaction"})
			return
		}
		action, payload = "RemoteStopTransaction", v16.RemoteStopTransactionReq{TransactionId: body.TransactionID}
	case "reset":
		if body.Type == "" {
			body.Type = "Soft"
		}
		action, payload = "Reset", v16.ResetReq{Type: body.Type}
	case "unlock":
		if body.ConnectorID == 0 {
			body.ConnectorID = 1
		}
		action, payload = "UnlockConnector", v16.UnlockConnectorReq{ConnectorId: body.ConnectorID}
	case "charging-profile":
		purpose := "TxDefaultProfile"
		if body.ConnectorID == 0 {
			purpose = "ChargePointMaxProfile"
		}
		action, payload = "SetChargingProfile", v16.SetChargingProfileReq{ConnectorId: body.ConnectorID,
			CsChargingProfiles: v16.ChargingProfile{ChargingProfileId: 1, StackLevel: 0, ChargingProfilePurpose: purpose,
				ChargingProfileKind: "Absolute", ChargingSchedule: v16.ChargingSchedule{ChargingRateUnit: "W",
					ChargingSchedulePeriod: []v16.ChargingSchedulePeriod{{StartPeriod: 0, Limit: body.LimitW}}}}}
	case "clear-charging-profile":
		action, payload = "ClearChargingProfile", v16.ClearChargingProfileReq{}
	case "trigger":
		action, payload = "TriggerMessage", v16.TriggerMessageReq{RequestedMessage: body.Message}
	case "configuration":
		action, payload = "ChangeConfiguration", v16.ChangeConfigurationReq{Key: body.Key, Value: body.Value}
	case "availability":
		if body.Type == "" {
			body.Type = "Inoperative"
		}
		action, payload = "ChangeAvailability", v16.ChangeAvailabilityReq{ConnectorId: body.ConnectorID, Type: body.Type}
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown command " + command})
		return
	}
	resp, err := s.Call(r.Context(), id, action, payload)
	switch {
	case err == errNotConnected:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case err == errTimeout:
		writeJSON(w, http.StatusGatewayTimeout, map[string]string{"error": err.Error()})
	case err != nil:
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
	default:
		w.Header().Set("Content-Type", "application/json")
		w.Write(resp)
	}
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	connected, active := len(s.sessions), len(s.txs)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "# TYPE mockcpms_connected_chargers gauge\nmockcpms_connected_chargers %d\n", connected)
	fmt.Fprintf(w, "# TYPE mockcpms_active_transactions gauge\nmockcpms_active_transactions %d\n", active)
	fmt.Fprintf(w, "# TYPE mockcpms_messages_received_total counter\nmockcpms_messages_received_total %d\n", s.msgIn.Load())
	fmt.Fprintf(w, "# TYPE mockcpms_messages_sent_total counter\nmockcpms_messages_sent_total %d\n", s.msgOut.Load())
	fmt.Fprintf(w, "# TYPE mockcpms_rejected_connections_total counter\nmockcpms_rejected_connections_total %d\n", s.rejected.Load())
	fmt.Fprintf(w, "# TYPE mockcpms_transactions_total counter\nmockcpms_transactions_total %d\n", s.txSeq.Load())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
