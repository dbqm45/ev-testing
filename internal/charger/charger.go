// Package charger implements a virtual OCPP charge point: connection
// management with reconnect/backoff, the BootNotification handshake,
// heartbeats, charging sessions with meter values, an offline transaction
// queue, Central System commands and injectable hardware faults. The OCPP
// version (1.6J or 2.0.1) is chosen per connection by the WebSocket
// subprotocol negotiation and handled by a protocol adapter.
package charger

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/dbqm45/ev-testing/internal/metrics"
	"github.com/dbqm45/ev-testing/internal/netfault"
	"github.com/dbqm45/ev-testing/internal/ocpp"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
)

// Errors returned by calls.
var (
	ErrOffline     = errors.New("charger is offline")
	ErrQueued      = errors.New("queued until the CPMS is reachable")
	ErrTimeout     = errors.New("no response within call timeout")
	ErrConnLost    = errors.New("connection lost before response")
	ErrNoConnector = errors.New("no available connector")
)

// State is the connection state of a charger.
type State int32

const (
	StateOffline State = iota
	StateConnecting
	StateBooting
	StateOnline
	StateRebooting
)

func (s State) String() string {
	return [...]string{"offline", "connecting", "booting", "online", "rebooting"}[s]
}

// Tracer receives every OCPP frame sent or received.
type Tracer interface {
	Trace(chargerID, direction string, frame []byte)
}

// Options configure a charger.
type Options struct {
	ID       string
	URL      string // full WebSocket URL including the charge point id
	Protocol string // ocpp1.6 (default) | ocpp2.0.1 | auto
	Header   http.Header
	Profile  Profile
	IDTag    string // default RFID tag presented by the driver
	RunID    string // prefix of OCPP message ids, used as correlation id
	Link     *netfault.Link
	Hub      *metrics.Hub
	Tracer   Tracer
	Security Security
}

// Charger is a virtual charge point.
type Charger struct {
	opts   Options
	p      Profile
	link   *netfault.Link
	hub    *metrics.Hub
	events *EventLog
	seq    atomic.Uint64
	state  atomic.Int32
	offer  []string // subprotocols offered in the handshake
	proto  atomic.Pointer[adapterBox]
	// notifySeq numbers OCPP 2.0.1 NotifyEvent messages and event ids.
	notifySeq atomic.Int64

	ctx      atomic.Pointer[context.Context] // lifetime of Run
	rebootCh chan time.Duration
	wake     chan struct{} // ends a bricked state

	mu             sync.Mutex
	conn           *websocket.Conn
	dropConn       context.CancelFunc
	dropReason     string
	connectors     []*Connector
	queue          []*queuedCall
	flushing       bool
	heartbeat      time.Duration
	meterInterval  time.Duration
	disconnectedAt time.Time
	limitW         float64
	config         map[string]string
	nextLocalTx    int
	bootReason     string // reason reported by the next BootNotification
	password       string // Basic auth password (security profiles 1, 2)
	secEvents      []securityEvent
	firmware       string // installed firmware version
	fw             *firmwareJob
	fwFault        string

	writeMu sync.Mutex
	callMu  sync.Mutex
	pendMu  sync.Mutex
	pending map[string]chan *ocpp.Message
}

type queuedCall struct {
	action    string
	droppable bool       // periodic meter values may be dropped when the queue is full
	build     func() any // returns nil when the message became obsolete
	onResult  func(json.RawMessage)
	attempts  int
}

// New creates a charger. Call Run to bring it online.
func New(opts Options) *Charger {
	offer, err := Offer(opts.Protocol)
	if err != nil {
		offer = []string{v16.Protocol} // definitions are validated before chargers are built
	}
	if opts.Link == nil {
		opts.Link = netfault.NewLink()
	}
	if opts.Hub == nil {
		opts.Hub = metrics.NewHub()
	}
	p := opts.Profile.WithDefaults()
	c := &Charger{
		opts: opts, p: p, link: opts.Link, hub: opts.Hub, events: newEventLog(),
		rebootCh: make(chan time.Duration, 1), wake: make(chan struct{}, 1), pending: map[string]chan *ocpp.Message{},
		heartbeat: 60 * time.Second, meterInterval: p.MeterInterval, offer: offer, bootReason: "PowerUp",
		password: opts.Security.Password, firmware: p.Firmware,
	}
	c.proto.Store(&adapterBox{adapterFor(offer[0])})
	for i := 1; i <= p.Connectors; i++ {
		c.connectors = append(c.connectors, &Connector{ID: i, status: v16.StatusAvailable, errorCode: v16.ErrNoError, soc: 20})
	}
	c.config = map[string]string{
		"AuthorizeRemoteTxRequests":  fmt.Sprint(*p.AuthorizeRemoteTx),
		"LocalAuthorizeOffline":      fmt.Sprint(*p.LocalAuthorizeOffline),
		"ConnectionTimeOut":          "60",
		"StopTransactionOnInvalidId": "true",
		"MeterValuesSampledData":     "Energy.Active.Import.Register,Power.Active.Import,SoC",
	}
	return c
}

// lifetime returns the context of Run (Background before Run starts).
func (c *Charger) lifetime() context.Context {
	if p := c.ctx.Load(); p != nil {
		return *p
	}
	return context.Background()
}

// ID returns the charge point identity.
func (c *Charger) ID() string { return c.opts.ID }

// IDTag returns the RFID tag the charger presents for local sessions.
func (c *Charger) IDTag() string { return c.opts.IDTag }

// Profile returns the effective profile.
func (c *Charger) Profile() Profile { return c.p }

// Link returns the charger's network link.
func (c *Charger) Link() *netfault.Link { return c.link }

// State returns the connection state.
func (c *Charger) State() State { return State(c.state.Load()) }

// Online reports whether the charger is connected and accepted by the CPMS.
func (c *Charger) Online() bool { return c.State() == StateOnline }

func (c *Charger) setState(s State) { c.state.Store(int32(s)) }

// Events returns the timeline since t.
func (c *Charger) Events(since time.Time) []Event { return c.events.Since(since) }

// HasEvent reports whether an event matching pattern happened since t.
func (c *Charger) HasEvent(pattern string, since time.Time) bool { return c.events.Has(pattern, since) }

// Mark records a custom event, e.g. a scenario action applied to the charger.
func (c *Charger) Mark(typ, detail string) { c.event(typ, detail) }

func (c *Charger) event(typ, detail string) { c.events.add(typ, detail) }

// Run connects to the CPMS and keeps the charger alive until ctx ends.
func (c *Charger) Run(ctx context.Context) {
	c.ctx.Store(&ctx)
	backoff := c.p.ReconnectMin
	for {
		if ctx.Err() != nil {
			c.setState(StateOffline)
			return
		}
		for c.bricked() {
			c.setState(StateOffline)
			select {
			case <-ctx.Done():
				return
			case <-c.wake:
			}
		}
		wasOnline := c.session(ctx)
		if ctx.Err() != nil {
			c.setState(StateOffline)
			return
		}
		var wait time.Duration
		select {
		case d := <-c.rebootCh:
			c.setState(StateRebooting)
			wait, backoff = d, c.p.ReconnectMin
		default:
			if wasOnline {
				backoff = c.p.ReconnectMin
			}
			// Full jitter avoids synchronised reconnect waves.
			wait = backoff/2 + time.Duration(rand.Int64N(int64(backoff/2)+1))
			backoff = min(backoff*2, c.p.ReconnectMax)
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			c.setState(StateOffline)
			return
		case <-t.C:
		}
	}
}

// session runs one WebSocket connection from dial to close.
func (c *Charger) session(ctx context.Context) (wasOnline bool) {
	c.setState(StateConnecting)
	dialer := &websocket.Dialer{
		NetDialContext:   c.link.Dial,
		Subprotocols:     c.offer,
		HandshakeTimeout: 15 * time.Second,
		TLSClientConfig:  c.opts.Security.TLS,
	}
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	ws, resp, err := dialer.DialContext(dctx, c.opts.URL, c.handshakeHeader())
	cancel()
	if err != nil {
		detail := err.Error()
		if resp != nil {
			detail = fmt.Sprintf("HTTP %d during WebSocket upgrade", resp.StatusCode)
		}
		c.hub.Inc(metrics.ConnectFailures, 1)
		c.event("connect_failed", detail)
		c.classifyDialError(err, resp)
		c.setState(StateOffline)
		return false
	}
	negotiated := ws.Subprotocol()
	if !slices.Contains(c.offer, negotiated) {
		// Lenient like real chargers: assume the preferred version.
		c.event("subprotocol_mismatch", fmt.Sprintf("offered %s, got %q", strings.Join(c.offer, ","), negotiated))
		negotiated = c.offer[0]
	}
	c.proto.Store(&adapterBox{adapterFor(negotiated)})
	c.hub.Inc(metrics.Connects, 1)
	c.event("connected", negotiated)

	connCtx, stop := context.WithCancel(ctx)
	readTimeout := 2*c.p.PingInterval + 5*time.Second
	_ = ws.SetReadDeadline(time.Now().Add(readTimeout))
	ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(readTimeout)) })

	c.mu.Lock()
	c.conn, c.dropConn, c.dropReason = ws, stop, ""
	c.mu.Unlock()
	c.setState(StateBooting)

	done := make(chan struct{})
	go func() {
		defer close(done)
		c.readLoop(ws, readTimeout)
	}()
	go c.pingLoop(connCtx, ws)
	go func() {
		if c.boot(connCtx) {
			c.onOnline(connCtx)
		}
	}()

	select {
	case <-done:
	case <-connCtx.Done():
	}
	stop()
	c.mu.Lock()
	wasOnline = c.State() == StateOnline
	c.conn = nil
	reason := c.dropReason
	if wasOnline {
		c.disconnectedAt = time.Now()
	}
	c.setState(StateOffline)
	c.mu.Unlock()
	_ = ws.Close()
	<-done
	c.failPending()
	c.hub.Inc(metrics.Disconnects, 1)
	c.event("disconnected", reason)
	return wasOnline
}

// drop closes the current connection.
func (c *Charger) drop(reason string) {
	c.mu.Lock()
	if c.dropReason == "" {
		c.dropReason = reason
	}
	stop := c.dropConn
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (c *Charger) readLoop(ws *websocket.Conn, readTimeout time.Duration) {
	for {
		_, data, err := ws.ReadMessage()
		if err != nil {
			c.drop(classifyReadError(err))
			return
		}
		_ = ws.SetReadDeadline(time.Now().Add(readTimeout))
		c.hub.Inc(metrics.MessagesReceived, 1)
		c.trace("in", data)
		msg, err := ocpp.Parse(data)
		if err != nil {
			c.event("protocol_error", err.Error())
			if msg != nil && msg.Type == ocpp.TypeCall && msg.ID != "" {
				frame, _ := ocpp.Error(msg.ID, c.adapter().formatError(), err.Error())
				_ = c.writeFrame(ws, frame)
			}
			continue
		}
		switch msg.Type {
		case ocpp.TypeCall:
			go c.handleCall(ws, msg)
		case ocpp.TypeCallResult, ocpp.TypeCallError:
			c.resolve(msg)
		}
	}
}

func classifyReadError(err error) string {
	var ce *websocket.CloseError
	switch {
	case errors.As(err, &ce):
		return fmt.Sprintf("closed by CPMS (code %d %s)", ce.Code, ce.Text)
	case strings.Contains(err.Error(), "timeout"):
		return "read timeout (no traffic, ping unanswered)"
	case strings.Contains(err.Error(), "reset by peer"):
		return "connection reset by peer"
	default:
		return err.Error()
	}
}

func (c *Charger) pingLoop(ctx context.Context, ws *websocket.Conn) {
	t := time.NewTicker(c.p.PingInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				c.drop("ping failed: " + err.Error())
				return
			}
		}
	}
}

func (c *Charger) writeFrame(ws *websocket.Conn, frame []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := ws.WriteMessage(websocket.TextMessage, frame); err != nil {
		c.drop("write failed: " + err.Error())
		return err
	}
	c.hub.Inc(metrics.MessagesSent, 1)
	c.trace("out", frame)
	return nil
}

func (c *Charger) trace(dir string, frame []byte) {
	if c.opts.Tracer != nil {
		c.opts.Tracer.Trace(c.opts.ID, dir, frame)
	}
}

func (c *Charger) resolve(msg *ocpp.Message) {
	c.pendMu.Lock()
	ch, ok := c.pending[msg.ID]
	c.pendMu.Unlock()
	if !ok {
		c.event("unexpected_response", fmt.Sprintf("message id %q", msg.ID))
		return
	}
	select {
	case ch <- msg:
	default:
	}
}

func (c *Charger) failPending() {
	c.pendMu.Lock()
	defer c.pendMu.Unlock()
	for _, ch := range c.pending {
		select {
		case ch <- nil:
		default:
		}
	}
}

func (c *Charger) nextID() string {
	// The id doubles as a correlation id: run / charger / sequence.
	return fmt.Sprintf("%s.%s.%d", c.opts.RunID, c.opts.ID, c.seq.Add(1))
}

// doCall sends a CALL and waits for the answer. OCPP allows a single
// outstanding CALL per direction, so calls are serialised.
func (c *Charger) doCall(ctx context.Context, action string, req, resp any) error {
	return c.callWith(ctx, action, req, resp, false)
}

func (c *Charger) callWith(ctx context.Context, action string, req, resp any, probe bool) error {
	c.callMu.Lock()
	defer c.callMu.Unlock()

	c.mu.Lock()
	ws := c.conn
	c.mu.Unlock()
	st := c.State()
	if ws == nil || (st != StateOnline && !(st == StateBooting && action == "BootNotification")) {
		return ErrOffline
	}
	id := c.nextID()
	frame, err := ocpp.Call(id, action, req)
	if err != nil {
		return err
	}
	ch := make(chan *ocpp.Message, 1)
	c.pendMu.Lock()
	c.pending[id] = ch
	c.pendMu.Unlock()
	defer func() {
		c.pendMu.Lock()
		delete(c.pending, id)
		c.pendMu.Unlock()
	}()

	record := func(d time.Duration, o metrics.Outcome) {
		if !probe {
			c.hub.CallDone(action, d, o)
		}
	}
	start := time.Now()
	if err := c.writeFrame(ws, frame); err != nil {
		record(0, metrics.ConnLost)
		return ErrConnLost
	}
	timer := time.NewTimer(c.p.CallTimeout)
	defer timer.Stop()
	select {
	case msg := <-ch:
		lat := time.Since(start)
		if msg == nil {
			record(lat, metrics.ConnLost)
			return ErrConnLost
		}
		if msg.Type == ocpp.TypeCallError {
			record(lat, metrics.CallError)
			c.event("call_error:"+action+":"+msg.ErrorCode, msg.ErrorDescription)
			return &ocpp.CallError{Code: msg.ErrorCode, Description: msg.ErrorDescription}
		}
		record(lat, metrics.OK)
		if resp != nil {
			if err := json.Unmarshal(msg.Payload, resp); err != nil {
				c.event("invalid_response:"+action, err.Error())
				return fmt.Errorf("invalid %s response: %w", action, err)
			}
		}
		return nil
	case <-timer.C:
		record(c.p.CallTimeout, metrics.Timeout)
		c.event("timeout:"+action, fmt.Sprintf("no response within %s", c.p.CallTimeout))
		return ErrTimeout
	case <-ctx.Done():
		return ctx.Err()
	}
}

// txCall sends a transaction related message. When the CPMS cannot be
// reached it is queued and delivered in order after the next successful
// BootNotification, as OCPP requires. droppable marks periodic meter values,
// the only messages that may be discarded when the queue is full.
func (c *Charger) txCall(ctx context.Context, action string, droppable bool, build func() any, resp any, onLate func(json.RawMessage)) error {
	enqueue := func() error {
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.queue) >= c.p.OfflineQueueSize {
			// Drop the oldest meter value to make room; never drop Start/Stop.
			for i, q := range c.queue {
				if q.droppable {
					c.queue = append(c.queue[:i], c.queue[i+1:]...)
					break
				}
			}
		}
		c.queue = append(c.queue, &queuedCall{action: action, droppable: droppable, build: build, onResult: onLate})
		c.hub.Inc(metrics.OfflineQueued, 1)
		c.events.add("queued:"+action, "")
		return ErrQueued
	}
	c.mu.Lock()
	mustQueue := c.State() != StateOnline || len(c.queue) > 0 || c.flushing
	c.mu.Unlock()
	if mustQueue {
		return enqueue()
	}
	req := build()
	if req == nil {
		return nil
	}
	err := c.doCall(ctx, action, req, resp)
	if errors.Is(err, ErrOffline) || errors.Is(err, ErrConnLost) {
		return enqueue()
	}
	return err
}

func (c *Charger) flushQueue(ctx context.Context) {
	c.mu.Lock()
	if c.flushing {
		c.mu.Unlock()
		return
	}
	c.flushing = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.flushing = false
		c.mu.Unlock()
	}()
	sent := 0
	for ctx.Err() == nil {
		c.mu.Lock()
		if len(c.queue) == 0 || c.State() != StateOnline {
			c.mu.Unlock()
			break
		}
		q := c.queue[0]
		c.mu.Unlock()

		pop := func() {
			c.mu.Lock()
			if len(c.queue) > 0 && c.queue[0] == q {
				c.queue = c.queue[1:]
			}
			c.mu.Unlock()
		}
		req := q.build()
		if req == nil {
			pop()
			continue
		}
		var raw json.RawMessage
		err := c.doCall(ctx, q.action, req, &raw)
		if errors.Is(err, ErrOffline) || errors.Is(err, ErrConnLost) || ctx.Err() != nil {
			break
		}
		q.attempts++
		if errors.Is(err, ErrTimeout) && q.attempts < 3 {
			continue
		}
		pop()
		sent++
		if err == nil && q.onResult != nil {
			q.onResult(raw)
		}
	}
	if sent > 0 {
		c.event("queue_flushed", fmt.Sprintf("%d queued messages delivered", sent))
	}
}

// QueueLen returns the number of undelivered transaction messages.
func (c *Charger) QueueLen() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.queue)
}

func (c *Charger) boot(ctx context.Context) bool {
	c.mu.Lock()
	reason := c.bootReason
	c.mu.Unlock()
	ad := c.adapter()
	for ctx.Err() == nil {
		status, interval, err := ad.boot(ctx, c, reason)
		retry := 10 * time.Second
		switch {
		case errors.Is(err, ErrConnLost), errors.Is(err, ErrOffline), ctx.Err() != nil:
			return false
		case err != nil:
			c.event("boot_failed", err.Error())
		case status == v16.RegistrationAccepted:
			c.hub.Inc(metrics.BootAccepted, 1)
			c.event("boot_accepted", fmt.Sprintf("%s, heartbeat interval %ds", ad.name(), interval))
			c.mu.Lock()
			defer c.mu.Unlock()
			if ctx.Err() != nil { // connection dropped while waiting for the answer
				return false
			}
			if interval > 0 {
				c.heartbeat = time.Duration(interval) * time.Second
			}
			c.bootReason = "PowerUp"
			c.setState(StateOnline)
			return true
		case status == v16.RegistrationPending:
			c.hub.Inc(metrics.BootPending, 1)
			c.event("boot_pending", "")
		default:
			c.hub.Inc(metrics.BootRejected, 1)
			c.event("boot_rejected", status)
			retry = 30 * time.Second
		}
		if err == nil && interval > 0 {
			retry = time.Duration(interval) * time.Second
		}
		t := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			t.Stop()
			return false
		case <-t.C:
		}
	}
	return false
}

func (c *Charger) onOnline(ctx context.Context) {
	c.mu.Lock()
	if !c.disconnectedAt.IsZero() {
		d := time.Since(c.disconnectedAt)
		c.disconnectedAt = time.Time{}
		c.hub.ObserveReconnect(d)
		c.events.add("reconnected", fmt.Sprintf("back online after %s", d.Round(time.Millisecond)))
	}
	c.mu.Unlock()
	c.sendStatus(ctx, 0, true)
	for _, conn := range c.connectors {
		c.sendStatus(ctx, conn.ID, true)
	}
	c.sendSecurityEvents(ctx)
	c.reportFirmwareAfterBoot(ctx)
	c.flushQueue(ctx)
	go c.heartbeatLoop(ctx)
}

func (c *Charger) heartbeatLoop(ctx context.Context) {
	for {
		c.mu.Lock()
		d := c.heartbeat
		c.mu.Unlock()
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		c.sendHeartbeat(ctx)
	}
}

func (c *Charger) sendHeartbeat(ctx context.Context) error {
	err := c.adapter().heartbeat(ctx, c)
	if err == nil {
		c.event("heartbeat_ok", "")
	}
	return err
}

func (c *Charger) sendStatus(ctx context.Context, connectorID int, force bool) {
	c.adapter().status(ctx, c, connectorID, force)
}

// Reboot power-cycles the charger. Soft resets end running transactions
// first; hard resets lose the connection immediately and report the
// transactions after rebooting.
func (c *Charger) Reboot(kind string) {
	bootReason := "PowerUp" // a hard reset is a power cycle
	if strings.EqualFold(kind, "soft") {
		bootReason = "LocalReset"
	}
	c.reboot(kind, bootReason)
}

func (c *Charger) reboot(kind, bootReason string) {
	c.mu.Lock()
	c.bootReason = bootReason
	c.mu.Unlock()
	c.queueSecurityEvent("ResetOrReboot", bootReason)
	reason := "HardReset"
	if strings.EqualFold(kind, "soft") {
		reason = "SoftReset"
	}
	c.event("reboot", kind)
	waits := c.stopAll(reason)
	if reason == "SoftReset" {
		deadline := time.After(10 * time.Second)
		for _, w := range waits {
			select {
			case <-w:
			case <-deadline:
			}
		}
	}
	select {
	case c.rebootCh <- c.p.BootDelay:
	default:
	}
	// The state switches to rebooting once the connection is down (in Run);
	// changing it here would hide that the charger was online, so the
	// reconnect after the reboot would not be recognised and measured.
	c.drop("reboot (" + kind + ")")
}

// Send makes the charger send a message on demand ("Heartbeat",
// "StatusNotification", "BootNotification", "DataTransfer").
func (c *Charger) Send(ctx context.Context, message string) error {
	switch message {
	case "Heartbeat":
		return c.sendHeartbeat(ctx)
	case "StatusNotification":
		c.sendStatus(ctx, 0, true)
		for _, conn := range c.connectors {
			c.sendStatus(ctx, conn.ID, true)
		}
		return nil
	case "BootNotification":
		status, _, err := c.adapter().boot(ctx, c, "Triggered")
		if err == nil {
			c.event("boot_"+strings.ToLower(status), "")
		}
		return err
	case "DataTransfer":
		status, err := c.adapter().dataTransfer(ctx, c)
		if err == nil {
			c.event("datatransfer:"+status, "")
		}
		return err
	}
	return fmt.Errorf("unsupported message %q", message)
}

// Probe sends a deliberately invalid message to check the CPMS error
// handling. Outcomes are recorded as events "probe:<kind>:<outcome>".
func (c *Charger) Probe(ctx context.Context, kind string) {
	outcome := func(err error) string {
		var ce *ocpp.CallError
		switch {
		case err == nil:
			return "accepted"
		case errors.As(err, &ce):
			c.event("probe:"+kind+":"+ce.Code, ce.Description)
			return "call_error"
		case errors.Is(err, ErrTimeout):
			return "timeout"
		case errors.Is(err, ErrOffline):
			return "offline"
		default:
			return "conn_lost"
		}
	}
	switch kind {
	case "unknown_action":
		c.event("probe:"+kind+":"+outcome(c.callWith(ctx, "EvTestUnknownAction", struct{}{}, nil, true)), "")
	case "invalid_payload":
		action, payload := c.adapter().invalidPayload()
		c.event("probe:"+kind+":"+outcome(c.callWith(ctx, action, payload, nil, true)), "")
	case "missing_fields":
		c.event("probe:"+kind+":"+outcome(c.callWith(ctx, "BootNotification", map[string]any{}, nil, true)), "")
	case "invalid_json":
		c.mu.Lock()
		ws := c.conn
		c.mu.Unlock()
		if ws == nil {
			c.event("probe:"+kind+":offline", "")
			return
		}
		_ = c.writeFrame(ws, []byte(`[2,"evtest-garbage","Heartbeat",{`))
		time.Sleep(time.Second)
		c.mu.Lock()
		same := c.conn == ws
		c.mu.Unlock()
		if same && c.callWith(ctx, "Heartbeat", struct{}{}, nil, true) == nil {
			c.event("probe:"+kind+":survived", "connection kept, Heartbeat still answered")
		} else {
			c.event("probe:"+kind+":disconnected", "CPMS dropped the connection or stopped answering")
		}
	default:
		c.event("probe:"+kind+":unsupported", "")
	}
}
