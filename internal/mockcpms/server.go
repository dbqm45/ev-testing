// Package mockcpms is a small OCPP Central System (1.6J and 2.0.1, chosen
// per connection by WebSocket subprotocol negotiation) used for demos, the
// project's own end-to-end tests and as a reference target. Its behaviour can
// be degraded on purpose (slow responses, errors, dropped answers, rejecting
// reconnects) to show how the platform detects regressions.
package mockcpms

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/dbqm45/ev-testing/internal/ocpp"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
	v201 "github.com/dbqm45/ev-testing/internal/ocpp/v201"
)

// Options configure the Central System.
type Options struct {
	HeartbeatInterval int           // seconds, returned in BootNotification.conf
	PingInterval      time.Duration // WebSocket ping interval (0 = 30s)
	BootStatus        string        // Accepted (default), Pending or Rejected
	// Protocols are the supported OCPP versions in order of preference; the
	// first one the charger also offers is selected. Default: ocpp2.0.1,
	// ocpp1.6.
	Protocols []string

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
	// BaseReportOnBoot asks every OCPP 2.0.1 charger for its device model
	// (GetBaseReport FullInventory) right after an accepted BootNotification,
	// as many CSMS do.
	BaseReportOnBoot bool

	// Password requires HTTP Basic auth (security profiles 1 and 2): user =
	// charge point id, password = this value with "{id}" replaced by the id.
	// The password command changes it per charger.
	Password string
	// TLS serves wss (security profiles 2 and 3). With ClientAuth set to
	// require a certificate, its common name must be the charge point id.
	TLS *tls.Config

	// FirmwareSize is the size of files served at /firmware/{name} (default
	// 128 KiB); FirmwareErrorRate answers that many downloads with HTTP 500.
	FirmwareSize      int
	FirmwareErrorRate float64

	Logger *slog.Logger
}

// Server is the mock Central System.
type Server struct {
	opts      Options
	upgrader  websocket.Upgrader
	txSeq     atomic.Int64
	startSeq  atomic.Int64 // OCPP 2.0.1 remoteStartId
	reportSeq atomic.Int64 // OCPP 2.0.1 GetBaseReport requestId
	msgIn     atomic.Int64
	msgOut    atomic.Int64
	rejected  atomic.Int64
	authFails atomic.Int64
	fwServed  atomic.Int64

	mu        sync.Mutex
	sessions  map[string]*session
	txs       map[string]*txInfo
	passwords map[string]string // passwords changed by the password command
}

type txInfo struct {
	ID          string    `json:"transaction_id"`
	ChargerID   string    `json:"charger_id"`
	ConnectorID int       `json:"connector_id"`
	IDTag       string    `json:"id_tag"`
	MeterStart  int       `json:"meter_start"`
	LastMeterWh int       `json:"last_meter_wh"`
	Started     time.Time `json:"started"`
}

type session struct {
	id        string
	proto     string // negotiated OCPP version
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
	report     *ReportInfo // last device model report (OCPP 2.0.1 NotifyReport)
	fwStatus   string
	secEvents  []string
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
	if len(opts.Protocols) == 0 {
		opts.Protocols = []string{v201.Protocol, v16.Protocol}
	}
	if opts.FirmwareSize <= 0 {
		opts.FirmwareSize = 128 << 10
	}
	s := &Server{opts: opts, sessions: map[string]*session{}, txs: map[string]*txInfo{}, passwords: map[string]string{}}
	s.upgrader = websocket.Upgrader{
		Subprotocols:    opts.Protocols,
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
	mux.HandleFunc("GET /firmware/{name}", s.handleFirmware)
	mux.HandleFunc("/", s.handleOCPP)
	return mux
}

// ListenAndServe serves on addr until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	hs := &http.Server{Addr: addr, Handler: s.Handler(), TLSConfig: s.opts.TLS}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
		s.closeAll()
	}()
	var err error
	if s.opts.TLS != nil {
		err = hs.ListenAndServeTLS("", "") // certificates come from TLSConfig
	} else {
		err = hs.ListenAndServe()
	}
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
	if status, why := s.authenticate(r, id); status != 0 {
		s.authFails.Add(1)
		s.opts.Logger.Info("rejecting charge point", "id", id, "reason", why)
		if status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Basic realm="OCPP"`)
		}
		http.Error(w, why, status)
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
	proto := ws.Subprotocol()
	if proto == "" {
		proto = v16.Protocol // no subprotocol negotiated: assume the most common version
	}
	ss := &session{id: id, proto: proto, srv: s, ws: ws, pending: map[string]chan *ocpp.Message{}, connected: time.Now(),
		lastSeen: time.Now(), connectors: map[int]string{}}
	s.mu.Lock()
	if prev := s.sessions[id]; prev != nil {
		prev.ws.Close() // the newest connection wins
	}
	s.sessions[id] = ss
	s.mu.Unlock()
	s.opts.Logger.Debug("charge point connected", "id", id, "protocol", proto)
	ss.serve()
	s.mu.Lock()
	if s.sessions[id] == ss {
		delete(s.sessions, id)
	}
	s.mu.Unlock()
	s.opts.Logger.Debug("charge point disconnected", "id", id)
}

// password returns the Basic auth password expected from a charge point.
func (s *Server) password(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pw, ok := s.passwords[id]; ok {
		return pw
	}
	return strings.ReplaceAll(s.opts.Password, "{id}", id)
}

// authenticate applies the security profile checks: Basic auth and the
// client certificate's common name. It returns an HTTP status (0 = ok).
func (s *Server) authenticate(r *http.Request, id string) (int, string) {
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		if cn := r.TLS.PeerCertificates[0].Subject.CommonName; cn != id {
			return http.StatusForbidden, fmt.Sprintf("client certificate is for %q, not %q", cn, id)
		}
	}
	if s.opts.Password == "" {
		return 0, ""
	}
	user, pass, ok := r.BasicAuth()
	switch {
	case !ok:
		return http.StatusUnauthorized, "basic auth required"
	case user != id:
		return http.StatusUnauthorized, "basic auth user must be the charge point id"
	case subtle.ConstantTimeCompare([]byte(pass), []byte(s.password(id))) != 1:
		return http.StatusUnauthorized, "wrong password"
	}
	return 0, ""
}

func (s *Server) handleFirmware(w http.ResponseWriter, r *http.Request) {
	if s.opts.FirmwareErrorRate > 0 && rand.Float64() < s.opts.FirmwareErrorRate {
		http.Error(w, "injected firmware server error", http.StatusInternalServerError)
		return
	}
	s.fwServed.Add(1)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprint(s.opts.FirmwareSize))
	chunk := make([]byte, 32<<10)
	for left := s.opts.FirmwareSize; left > 0; left -= len(chunk) {
		if _, err := w.Write(chunk[:min(len(chunk), left)]); err != nil {
			return
		}
	}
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
				ss.send(ocpp.Error(msg.ID, ss.errFormat(), err.Error()))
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
	requiredFields, occurrence := v16.Required, ocpp.ErrOccurenceConstraintViolation
	dispatch := ss.dispatch16
	if ss.is201() {
		requiredFields, occurrence, dispatch = v201.Required, ocpp.ErrOccurrenceConstraintViolation, ss.dispatch201
	}
	required, known := requiredFields[msg.Action]
	if !known {
		ss.send(ocpp.Error(msg.ID, ocpp.ErrNotImplemented, "unknown action "+msg.Action))
		return
	}
	if !o.Lenient {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(msg.Payload, &fields); err != nil {
			ss.send(ocpp.Error(msg.ID, ss.errFormat(), "payload is not an object"))
			return
		}
		for _, f := range required {
			if _, ok := fields[f]; !ok {
				ss.send(ocpp.Error(msg.ID, occurrence, "missing required field "+f))
				return
			}
		}
	}
	resp, cerr := dispatch(msg)
	if cerr != nil {
		ss.send(ocpp.Error(msg.ID, cerr.Code, cerr.Description))
		return
	}
	ss.send(ocpp.Result(msg.ID, resp))
	if msg.Action == "BootNotification" && ss.is201() && o.BaseReportOnBoot && o.BootStatus == v201.RegistrationAccepted {
		go ss.srv.Call(context.Background(), ss.id, "GetBaseReport",
			v201.GetBaseReportRequest{RequestId: int(ss.srv.reportSeq.Add(1)), ReportBase: v201.ReportFullInventory})
	}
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

func (ss *session) is201() bool { return ss.proto == v201.Protocol }

// errFormat is the CALLERROR code for malformed messages.
func (ss *session) errFormat() string {
	if ss.is201() {
		return ocpp.ErrFormatViolation
	}
	return ocpp.ErrFormationViolation
}

func decoder(msg *ocpp.Message) func(v any) *ocpp.CallError {
	return func(v any) *ocpp.CallError {
		if err := json.Unmarshal(msg.Payload, v); err != nil {
			return &ocpp.CallError{Code: ocpp.ErrTypeConstraintViolation, Description: err.Error()}
		}
		return nil
	}
}

func (ss *session) dispatch16(msg *ocpp.Message) (any, *ocpp.CallError) {
	s := ss.srv
	decode := decoder(msg)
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
			s.txs[strconv.Itoa(id)] = &txInfo{ID: strconv.Itoa(id), ChargerID: ss.id, ConnectorID: req.ConnectorId, IDTag: req.IdTag,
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
		delete(s.txs, strconv.Itoa(req.TransactionId))
		s.mu.Unlock()
		return v16.StopTransactionConf{IdTagInfo: &v16.IdTagInfo{Status: v16.AuthAccepted}}, nil
	case "MeterValues":
		var req v16.MeterValuesReq
		if e := decode(&req); e != nil {
			return nil, e
		}
		if req.TransactionId != nil {
			s.mu.Lock()
			if tx := s.txs[strconv.Itoa(*req.TransactionId)]; tx != nil {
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
	case "FirmwareStatusNotification", "SecurityEventNotification":
		ss.recordStatus(msg)
		return struct{}{}, nil
	default: // DiagnosticsStatusNotification
		return struct{}{}, nil
	}
}

// recordStatus keeps the firmware status and security events of a charger
// (same fields in OCPP 1.6 and 2.0.1).
func (ss *session) recordStatus(msg *ocpp.Message) {
	var p struct{ Status, Type string }
	_ = json.Unmarshal(msg.Payload, &p)
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if msg.Action == "FirmwareStatusNotification" {
		ss.fwStatus = p.Status
		return
	}
	ss.secEvents = append(ss.secEvents, p.Type)
	if len(ss.secEvents) > 20 {
		ss.secEvents = ss.secEvents[1:]
	}
}

// energyWh returns the energy register reading of meter values, -1 if absent.
func energyWh(mvs []v201.MeterValue) int {
	wh := -1
	for _, mv := range mvs {
		for _, sv := range mv.SampledValue {
			if sv.Measurand == "Energy.Active.Import.Register" || sv.Measurand == "" {
				v := sv.Value
				if sv.UnitOfMeasure != nil && sv.UnitOfMeasure.Unit == "kWh" {
					v *= 1000
				}
				wh = int(v)
			}
		}
	}
	return wh
}

func (ss *session) dispatch201(msg *ocpp.Message) (any, *ocpp.CallError) {
	s := ss.srv
	decode := decoder(msg)
	now := time.Now().UTC()
	switch msg.Action {
	case "BootNotification":
		var req v201.BootNotificationRequest
		if e := decode(&req); e != nil {
			return nil, e
		}
		ss.mu.Lock()
		ss.vendor, ss.model, ss.firmware = req.ChargingStation.VendorName, req.ChargingStation.Model, req.ChargingStation.FirmwareVersion
		ss.booted = s.opts.BootStatus == v201.RegistrationAccepted
		ss.mu.Unlock()
		return v201.BootNotificationResponse{Status: s.opts.BootStatus, CurrentTime: now, Interval: s.opts.HeartbeatInterval}, nil
	case "Heartbeat":
		return v201.HeartbeatResponse{CurrentTime: now}, nil
	case "Authorize":
		var req v201.AuthorizeRequest
		if e := decode(&req); e != nil {
			return nil, e
		}
		return v201.AuthorizeResponse{IdTokenInfo: v201.IdTokenInfo{Status: tagStatus(req.IdToken.IdToken)}}, nil
	case "TransactionEvent":
		var req v201.TransactionEventRequest
		if e := decode(&req); e != nil {
			return nil, e
		}
		var resp v201.TransactionEventResponse
		status := v201.AuthAccepted
		if req.IdToken != nil {
			status = tagStatus(req.IdToken.IdToken)
			resp.IdTokenInfo = &v201.IdTokenInfo{Status: status}
		}
		id := req.TransactionInfo.TransactionId
		wh := energyWh(req.MeterValue)
		s.mu.Lock()
		switch req.EventType {
		case v201.EventStarted:
			s.txSeq.Add(1)
			if status == v201.AuthAccepted {
				tx := &txInfo{ID: id, ChargerID: ss.id, IDTag: req.IdToken.GetToken(), Started: req.Timestamp}
				if req.Evse != nil {
					tx.ConnectorID = req.Evse.Id
				}
				if wh >= 0 {
					tx.MeterStart, tx.LastMeterWh = wh, wh
				}
				s.txs[id] = tx
			}
		case v201.EventUpdated:
			if tx := s.txs[id]; tx != nil && wh >= 0 {
				tx.LastMeterWh = wh
			}
		case v201.EventEnded:
			delete(s.txs, id)
		default:
			s.mu.Unlock()
			return nil, &ocpp.CallError{Code: ocpp.ErrPropertyConstraintViolation, Description: "invalid eventType " + req.EventType}
		}
		s.mu.Unlock()
		return resp, nil
	case "StatusNotification":
		var req v201.StatusNotificationRequest
		if e := decode(&req); e != nil {
			return nil, e
		}
		ss.mu.Lock()
		ss.connectors[req.EvseId] = req.ConnectorStatus
		ss.mu.Unlock()
		return v201.StatusNotificationResponse{}, nil
	case "DataTransfer":
		return v201.DataTransferResponse{Status: "Accepted"}, nil
	case "NotifyReport":
		var req v201.NotifyReportRequest
		if e := decode(&req); e != nil {
			return nil, e
		}
		ss.mu.Lock()
		if ss.report == nil || ss.report.RequestID != req.RequestId || req.SeqNo == 0 {
			ss.report = &ReportInfo{RequestID: req.RequestId}
		}
		r := ss.report
		r.Messages++
		r.Variables += len(req.ReportData)
		r.Complete = !req.Tbc
		r.ReceivedAt = now
		for _, d := range req.ReportData {
			name := d.Component.Name
			if d.Component.Evse != nil {
				name += fmt.Sprintf("[%d]", d.Component.Evse.Id)
			}
			if !slices.Contains(r.Components, name) {
				r.Components = append(r.Components, name)
			}
		}
		ss.mu.Unlock()
		return v201.NotifyReportResponse{}, nil
	case "FirmwareStatusNotification", "SecurityEventNotification":
		ss.recordStatus(msg)
		return struct{}{}, nil
	default: // MeterValues, NotifyEvent, status notifications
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

// ReportInfo summarises the last device model report of a charger.
type ReportInfo struct {
	RequestID  int       `json:"request_id"`
	Messages   int       `json:"messages"`
	Variables  int       `json:"variables"`
	Complete   bool      `json:"complete"` // the last message (tbc=false) arrived
	Components []string  `json:"components"`
	ReceivedAt time.Time `json:"received_at"`
}

func (r *ReportInfo) copy() *ReportInfo {
	if r == nil {
		return nil
	}
	c := *r
	c.Components = slices.Clone(r.Components)
	return &c
}

// ChargerInfo is returned by the REST API.
type ChargerInfo struct {
	ID         string         `json:"id"`
	Protocol   string         `json:"protocol"`
	Vendor     string         `json:"vendor"`
	Model      string         `json:"model"`
	Firmware   string         `json:"firmware"`
	Booted     bool           `json:"booted"`
	Connected  time.Time      `json:"connected_at"`
	LastSeen   time.Time      `json:"last_seen"`
	Connectors map[int]string `json:"connectors"`
	Report     *ReportInfo    `json:"report,omitempty"`
	// FirmwareStatus is the last FirmwareStatusNotification.
	FirmwareStatus string   `json:"firmware_status,omitempty"`
	SecurityEvents []string `json:"security_events,omitempty"`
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
		out = append(out, ChargerInfo{ID: ss.id, Protocol: ss.proto, Vendor: ss.vendor, Model: ss.model, Firmware: ss.firmware,
			Booted: ss.booted, Connected: ss.connected, LastSeen: ss.lastSeen, Connectors: conns, Report: ss.report.copy(),
			FirmwareStatus: ss.fwStatus, SecurityEvents: slices.Clone(ss.secEvents)})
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

// commandBody is the JSON body of POST /api/chargers/{id}/{command}.
type commandBody struct {
	ConnectorID   int             `json:"connectorId"`
	IDTag         string          `json:"idTag"`
	TransactionID json.RawMessage `json:"transactionId"` // number (1.6) or string (2.0.1)
	Type          string          `json:"type"`
	LimitW        float64         `json:"limitW"`
	Message       string          `json:"message"`
	Location      string          `json:"location"` // firmware: file URL (default: served by the mock)
	Version       string          `json:"version"`  // firmware: version in the default file name
	Password      string          `json:"password"` // password: new Basic auth password (default: random)
	Key           string          `json:"key"`
	Value         string          `json:"value"`
}

// transactionID returns the transaction id given as a JSON number or string.
func (b commandBody) transactionID() string {
	var str string
	if json.Unmarshal(b.TransactionID, &str) == nil {
		return str
	}
	var n json.Number
	if json.Unmarshal(b.TransactionID, &n) == nil && n.String() != "0" {
		return n.String()
	}
	return ""
}

// handleCommand implements POST /api/chargers/{id}/{command} with commands
// remote-start, remote-stop, reset, unlock, charging-profile,
// clear-charging-profile, trigger, configuration, availability, report
// (GetBaseReport; type = FullInventory, ConfigurationInventory or
// SummaryInventory), firmware (UpdateFirmware; location or version) and
// password (a new Basic auth password, applied once the charger accepts it). The
// request is translated to the OCPP version the charger is connected with.
func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	id, command := r.PathValue("id"), r.PathValue("command")
	var body commandBody
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	s.mu.Lock()
	ss := s.sessions[id]
	txID := body.transactionID()
	if command == "remote-stop" && txID == "" {
		for _, tx := range s.txs {
			if tx.ChargerID == id && (body.ConnectorID == 0 || tx.ConnectorID == body.ConnectorID) {
				txID = tx.ID
				break
			}
		}
	}
	s.mu.Unlock()
	if ss == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": errNotConnected.Error()})
		return
	}
	if command == "remote-stop" && txID == "" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active transaction"})
		return
	}
	if body.IDTag == "" {
		body.IDTag = "REMOTE-" + id
	}
	switch command {
	case "firmware":
		if body.Location == "" {
			if body.Version == "" {
				body.Version = "9.0.0"
			}
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			body.Location = fmt.Sprintf("%s://%s/firmware/evtest-%s.bin", scheme, r.Host, body.Version)
		}
	case "password":
		if body.Password == "" {
			body.Password = randomPassword()
		}
	}
	build := s.command16
	if ss.is201() {
		build = s.command201
	}
	action, payload, ok := build(command, body, txID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "unknown command " + command})
		return
	}
	resp, err := s.Call(r.Context(), id, action, payload)
	if err == nil && command == "password" && strings.Contains(string(resp), `"Accepted"`) {
		s.mu.Lock()
		s.passwords[id] = body.Password
		s.mu.Unlock()
	}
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

func (s *Server) command16(command string, body commandBody, txID string) (string, any, bool) {
	switch command {
	case "remote-start":
		req := v16.RemoteStartTransactionReq{IdTag: body.IDTag}
		if body.ConnectorID > 0 {
			req.ConnectorId = &body.ConnectorID
		}
		return "RemoteStartTransaction", req, true
	case "remote-stop":
		n, _ := strconv.Atoi(txID)
		return "RemoteStopTransaction", v16.RemoteStopTransactionReq{TransactionId: n}, true
	case "reset":
		if body.Type == "" {
			body.Type = "Soft"
		}
		return "Reset", v16.ResetReq{Type: body.Type}, true
	case "unlock":
		if body.ConnectorID == 0 {
			body.ConnectorID = 1
		}
		return "UnlockConnector", v16.UnlockConnectorReq{ConnectorId: body.ConnectorID}, true
	case "charging-profile":
		purpose := "TxDefaultProfile"
		if body.ConnectorID == 0 {
			purpose = "ChargePointMaxProfile"
		}
		return "SetChargingProfile", v16.SetChargingProfileReq{ConnectorId: body.ConnectorID,
			CsChargingProfiles: v16.ChargingProfile{ChargingProfileId: 1, StackLevel: 0, ChargingProfilePurpose: purpose,
				ChargingProfileKind: "Absolute", ChargingSchedule: v16.ChargingSchedule{ChargingRateUnit: "W",
					ChargingSchedulePeriod: []v16.ChargingSchedulePeriod{{StartPeriod: 0, Limit: body.LimitW}}}}}, true
	case "clear-charging-profile":
		return "ClearChargingProfile", v16.ClearChargingProfileReq{}, true
	case "trigger":
		return "TriggerMessage", v16.TriggerMessageReq{RequestedMessage: body.Message}, true
	case "firmware":
		retries, interval := 3, 5
		return "UpdateFirmware", v16.UpdateFirmwareReq{Location: body.Location, RetrieveDate: time.Now().UTC(),
			Retries: &retries, RetryInterval: &interval}, true
	case "password": // security extension: the password, hex encoded
		return "ChangeConfiguration", v16.ChangeConfigurationReq{Key: "AuthorizationKey", Value: hex.EncodeToString([]byte(body.Password))}, true
	case "report": // OCPP 1.6 has no device model; GetConfiguration returns all keys
		return "GetConfiguration", v16.GetConfigurationReq{}, true
	case "configuration":
		return "ChangeConfiguration", v16.ChangeConfigurationReq{Key: body.Key, Value: body.Value}, true
	case "availability":
		if body.Type == "" {
			body.Type = "Inoperative"
		}
		return "ChangeAvailability", v16.ChangeAvailabilityReq{ConnectorId: body.ConnectorID, Type: body.Type}, true
	}
	return "", nil, false
}

// variables201 maps OCPP 1.6 configuration keys accepted by the
// configuration command to OCPP 2.0.1 component.variable names.
var variables201 = map[string]string{
	"HeartbeatInterval":         "OCPPCommCtrlr.HeartbeatInterval",
	"WebSocketPingInterval":     "OCPPCommCtrlr.WebSocketPingInterval",
	"MeterValueSampleInterval":  "SampledDataCtrlr.TxUpdatedInterval",
	"AuthorizeRemoteTxRequests": "AuthCtrlr.AuthorizeRemoteStart",
	"LocalAuthorizeOffline":     "AuthCtrlr.LocalAuthorizeOffline",
}

func (s *Server) command201(command string, body commandBody, txID string) (string, any, bool) {
	switch command {
	case "remote-start":
		req := v201.RequestStartTransactionRequest{RemoteStartId: int(s.startSeq.Add(1)),
			IdToken: v201.IdToken{IdToken: body.IDTag, Type: "Central"}}
		if body.ConnectorID > 0 {
			req.EvseId = &body.ConnectorID
		}
		return "RequestStartTransaction", req, true
	case "remote-stop":
		return "RequestStopTransaction", v201.RequestStopTransactionRequest{TransactionId: txID}, true
	case "reset":
		switch body.Type {
		case "", "Soft":
			body.Type = "OnIdle"
		case "Hard":
			body.Type = "Immediate"
		}
		return "Reset", v201.ResetRequest{Type: body.Type}, true
	case "unlock":
		if body.ConnectorID == 0 {
			body.ConnectorID = 1
		}
		return "UnlockConnector", v201.UnlockConnectorRequest{EvseId: body.ConnectorID, ConnectorId: 1}, true
	case "charging-profile":
		purpose := "TxDefaultProfile"
		if body.ConnectorID == 0 {
			purpose = "ChargingStationMaxProfile"
		}
		return "SetChargingProfile", v201.SetChargingProfileRequest{EvseId: body.ConnectorID,
			ChargingProfile: v201.ChargingProfile{Id: 1, StackLevel: 0, ChargingProfilePurpose: purpose,
				ChargingProfileKind: "Absolute", ChargingSchedule: []v201.ChargingSchedule{{Id: 1, ChargingRateUnit: "W",
					ChargingSchedulePeriod: []v201.ChargingSchedulePeriod{{StartPeriod: 0, Limit: body.LimitW}}}}}}, true
	case "clear-charging-profile":
		return "ClearChargingProfile", v201.ClearChargingProfileRequest{}, true
	case "trigger":
		return "TriggerMessage", v201.TriggerMessageRequest{RequestedMessage: body.Message}, true
	case "firmware":
		retries, interval := 3, 5
		return "UpdateFirmware", v201.UpdateFirmwareRequest{RequestId: int(s.reportSeq.Add(1)), Retries: &retries,
			RetryInterval: &interval, Firmware: v201.Firmware{Location: body.Location, RetrieveDateTime: time.Now().UTC()}}, true
	case "password":
		return "SetVariables", v201.SetVariablesRequest{SetVariableData: []v201.SetVariableData{{AttributeValue: body.Password,
			Component: v201.Component{Name: "SecurityCtrlr"}, Variable: v201.Variable{Name: "BasicAuthPassword"}}}}, true
	case "report":
		if body.Type == "" {
			body.Type = v201.ReportFullInventory
		}
		return "GetBaseReport", v201.GetBaseReportRequest{RequestId: int(s.reportSeq.Add(1)), ReportBase: body.Type}, true
	case "configuration":
		name := body.Key
		if v, ok := variables201[name]; ok {
			name = v
		}
		comp, variable, found := strings.Cut(name, ".")
		if !found {
			comp, variable = "OCPPCommCtrlr", name
		}
		return "SetVariables", v201.SetVariablesRequest{SetVariableData: []v201.SetVariableData{{AttributeValue: body.Value,
			Component: v201.Component{Name: comp}, Variable: v201.Variable{Name: variable}}}}, true
	case "availability":
		if body.Type == "" {
			body.Type = "Inoperative"
		}
		req := v201.ChangeAvailabilityRequest{OperationalStatus: body.Type}
		if body.ConnectorID > 0 {
			req.Evse = &v201.EVSE{Id: body.ConnectorID}
		}
		return "ChangeAvailability", req, true
	}
	return "", nil, false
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
	fmt.Fprintf(w, "# TYPE mockcpms_auth_failures_total counter\nmockcpms_auth_failures_total %d\n", s.authFails.Load())
	fmt.Fprintf(w, "# TYPE mockcpms_firmware_downloads_total counter\nmockcpms_firmware_downloads_total %d\n", s.fwServed.Load())
	fmt.Fprintf(w, "# TYPE mockcpms_transactions_total counter\nmockcpms_transactions_total %d\n", s.txSeq.Load())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func randomPassword() string {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 24)
	for i := range b {
		b[i] = alphabet[rand.IntN(len(alphabet))]
	}
	return string(b)
}
