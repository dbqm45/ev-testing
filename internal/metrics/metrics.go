// Package metrics collects latency histograms and counters produced by the
// virtual fleet, both for the whole run and for the scenario in progress.
package metrics

import (
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Counter names.
const (
	MessagesSent      = "messages_sent"
	MessagesReceived  = "messages_received"
	Connects          = "connects"
	ConnectFailures   = "connect_failures"
	Disconnects       = "disconnects"
	BootAccepted      = "boot_accepted"
	BootPending       = "boot_pending"
	BootRejected      = "boot_rejected"
	SessionsStarted   = "sessions_started"
	SessionsCompleted = "sessions_completed"
	SessionsFailed    = "sessions_failed"
	SessionsRejected  = "sessions_rejected"
	CommandsReceived  = "commands_received"
	OfflineQueued     = "offline_queued"
	FaultsInjected    = "faults_injected"
)

// Outcome of a request sent by a charger.
type Outcome int

const (
	OK Outcome = iota
	CallError
	Timeout
	ConnLost
)

const reservoirSize = 20000

// Histogram keeps exact count/mean/max and a uniform reservoir sample for
// percentiles.
type Histogram struct {
	mu      sync.Mutex
	count   int64
	sum     float64
	max     float64
	samples []float64
}

// Observe records a duration.
func (h *Histogram) Observe(d time.Duration) {
	ms := float64(d) / float64(time.Millisecond)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.count++
	h.sum += ms
	if ms > h.max {
		h.max = ms
	}
	if len(h.samples) < reservoirSize {
		h.samples = append(h.samples, ms)
	} else if i := rand.Int64N(h.count); i < reservoirSize {
		h.samples[i] = ms
	}
}

// HistSnapshot is an immutable view of a histogram. Values are milliseconds.
type HistSnapshot struct {
	Count  int64   `json:"count"`
	MeanMs float64 `json:"mean_ms"`
	P50Ms  float64 `json:"p50_ms"`
	P95Ms  float64 `json:"p95_ms"`
	P99Ms  float64 `json:"p99_ms"`
	MaxMs  float64 `json:"max_ms"`
}

// Snapshot computes percentiles.
func (h *Histogram) Snapshot() HistSnapshot {
	h.mu.Lock()
	s := append([]float64(nil), h.samples...)
	snap := HistSnapshot{Count: h.count, MaxMs: round(h.max)}
	if h.count > 0 {
		snap.MeanMs = round(h.sum / float64(h.count))
	}
	h.mu.Unlock()
	sort.Float64s(s)
	snap.P50Ms = round(percentile(s, 0.50))
	snap.P95Ms = round(percentile(s, 0.95))
	snap.P99Ms = round(percentile(s, 0.99))
	return snap
}

func percentile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(q*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	return sorted[idx]
}

func round(v float64) float64 { return math.Round(v*100) / 100 }

type actionStats struct {
	latency Histogram
	sent    atomic.Int64
	ok      atomic.Int64
	errors  atomic.Int64
	timeout atomic.Int64
	lost    atomic.Int64
}

// Collector aggregates metrics over a time window.
type Collector struct {
	start time.Time
	end   atomic.Pointer[time.Time]

	mu       sync.Mutex
	actions  map[string]*actionStats
	counters map[string]*atomic.Int64

	latency      Histogram
	reconnect    Histogram
	sessionStart Histogram
}

// NewCollector starts a collection window now.
func NewCollector() *Collector {
	return &Collector{start: time.Now(), actions: map[string]*actionStats{}, counters: map[string]*atomic.Int64{}}
}

func (c *Collector) action(name string) *actionStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.actions[name]
	if !ok {
		a = &actionStats{}
		c.actions[name] = a
	}
	return a
}

func (c *Collector) counter(name string) *atomic.Int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.counters[name]
	if !ok {
		v = &atomic.Int64{}
		c.counters[name] = v
	}
	return v
}

// Counter returns the current value of a named counter.
func (c *Collector) Counter(name string) int64 { return c.counter(name).Load() }

// CallDone records the outcome of a request sent by a charger.
func (c *Collector) CallDone(action string, d time.Duration, o Outcome) {
	a := c.action(action)
	a.sent.Add(1)
	switch o {
	case OK:
		a.ok.Add(1)
		a.latency.Observe(d)
		c.latency.Observe(d)
	case CallError:
		a.errors.Add(1)
		a.latency.Observe(d)
		c.latency.Observe(d)
	case Timeout:
		a.timeout.Add(1)
	case ConnLost:
		a.lost.Add(1)
	}
}

// Inc increments a named counter.
func (c *Collector) Inc(name string, n int64) { c.counter(name).Add(n) }

// ObserveReconnect records the time from losing the connection to being
// accepted by the CPMS again.
func (c *Collector) ObserveReconnect(d time.Duration) { c.reconnect.Observe(d) }

// ObserveSessionStart records the time from plug-in to an accepted
// StartTransaction.
func (c *Collector) ObserveSessionStart(d time.Duration) { c.sessionStart.Observe(d) }

// Freeze ends the collection window.
func (c *Collector) Freeze() {
	now := time.Now()
	c.end.CompareAndSwap(nil, &now)
}

// ActionSnapshot holds per OCPP action statistics.
type ActionSnapshot struct {
	Sent       int64        `json:"sent"`
	OK         int64        `json:"ok"`
	CallErrors int64        `json:"call_errors"`
	Timeouts   int64        `json:"timeouts"`
	ConnLost   int64        `json:"conn_lost"`
	ErrorRate  float64      `json:"error_rate"`
	Latency    HistSnapshot `json:"latency"`
}

// Snapshot is the JSON friendly result of a collection window.
type Snapshot struct {
	DurationSec  float64                   `json:"duration_sec"`
	Calls        int64                     `json:"calls"`
	CallErrors   int64                     `json:"call_errors"`
	Timeouts     int64                     `json:"timeouts"`
	ConnLost     int64                     `json:"conn_lost"`
	ErrorRate    float64                   `json:"error_rate"`
	Throughput   float64                   `json:"messages_per_sec"`
	Latency      HistSnapshot              `json:"latency"`
	Reconnect    HistSnapshot              `json:"reconnect"`
	SessionStart HistSnapshot              `json:"session_start"`
	Actions      map[string]ActionSnapshot `json:"actions"`
	Counters     map[string]int64          `json:"counters"`
}

// SessionSuccessRate returns started/(started+failed) or -1 if no session
// was attempted. Sessions deliberately rejected by the CPMS (invalid RFID)
// are not failures.
func (s Snapshot) SessionSuccessRate() float64 {
	started, failed := s.Counters[SessionsStarted], s.Counters[SessionsFailed]
	if started+failed == 0 {
		return -1
	}
	return float64(started) / float64(started+failed)
}

// Snapshot returns the current state of the collector.
func (c *Collector) Snapshot() Snapshot {
	end := time.Now()
	if e := c.end.Load(); e != nil {
		end = *e
	}
	s := Snapshot{
		DurationSec:  round(end.Sub(c.start).Seconds()),
		Latency:      c.latency.Snapshot(),
		Reconnect:    c.reconnect.Snapshot(),
		SessionStart: c.sessionStart.Snapshot(),
		Actions:      map[string]ActionSnapshot{},
		Counters:     map[string]int64{},
	}
	c.mu.Lock()
	actions := make(map[string]*actionStats, len(c.actions))
	for k, v := range c.actions {
		actions[k] = v
	}
	for k, v := range c.counters {
		s.Counters[k] = v.Load()
	}
	c.mu.Unlock()
	for name, a := range actions {
		as := ActionSnapshot{
			Sent: a.sent.Load(), OK: a.ok.Load(), CallErrors: a.errors.Load(),
			Timeouts: a.timeout.Load(), ConnLost: a.lost.Load(), Latency: a.latency.Snapshot(),
		}
		if answered := as.Sent - as.ConnLost; answered > 0 {
			as.ErrorRate = float64(as.CallErrors+as.Timeouts) / float64(answered)
		}
		s.Actions[name] = as
		s.Calls += as.Sent
		s.CallErrors += as.CallErrors
		s.Timeouts += as.Timeouts
		s.ConnLost += as.ConnLost
	}
	if answered := s.Calls - s.ConnLost; answered > 0 {
		s.ErrorRate = float64(s.CallErrors+s.Timeouts) / float64(answered)
	}
	if s.DurationSec > 0 {
		s.Throughput = round(float64(s.Counters[MessagesSent]+s.Counters[MessagesReceived]) / s.DurationSec)
	}
	return s
}

// Hub fans observations out to the run-wide collector and to the collector
// of the scenario currently running.
type Hub struct {
	global *Collector
	scoped atomic.Pointer[Collector]
}

// NewHub creates a hub with a fresh global collector.
func NewHub() *Hub { return &Hub{global: NewCollector()} }

// Global returns the run-wide collector.
func (h *Hub) Global() *Collector { return h.global }

// BeginScope starts a new scenario-scoped collector.
func (h *Hub) BeginScope() { h.scoped.Store(NewCollector()) }

// EndScope stops the scenario-scoped collector and returns its snapshot.
func (h *Hub) EndScope() Snapshot {
	c := h.scoped.Swap(nil)
	if c == nil {
		return Snapshot{}
	}
	c.Freeze()
	return c.Snapshot()
}

func (h *Hub) each(fn func(*Collector)) {
	fn(h.global)
	if c := h.scoped.Load(); c != nil {
		fn(c)
	}
}

func (h *Hub) CallDone(action string, d time.Duration, o Outcome) {
	h.each(func(c *Collector) { c.CallDone(action, d, o) })
}

func (h *Hub) Inc(name string, n int64) { h.each(func(c *Collector) { c.Inc(name, n) }) }

func (h *Hub) ObserveReconnect(d time.Duration) {
	h.each(func(c *Collector) { c.ObserveReconnect(d) })
}

func (h *Hub) ObserveSessionStart(d time.Duration) {
	h.each(func(c *Collector) { c.ObserveSessionStart(d) })
}

// WritePrometheus renders run-wide metrics in the Prometheus text format.
func (h *Hub) WritePrometheus(w io.Writer, gauges map[string]float64) {
	s := h.global.Snapshot()
	names := make([]string, 0, len(s.Counters))
	for k := range s.Counters {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		fmt.Fprintf(w, "# TYPE evtest_%s_total counter\nevtest_%s_total %d\n", k, k, s.Counters[k])
	}
	gnames := make([]string, 0, len(gauges))
	for k := range gauges {
		gnames = append(gnames, k)
	}
	sort.Strings(gnames)
	for _, k := range gnames {
		fmt.Fprintf(w, "# TYPE evtest_%s gauge\nevtest_%s %g\n", k, k, gauges[k])
	}
	actions := make([]string, 0, len(s.Actions))
	for k := range s.Actions {
		actions = append(actions, k)
	}
	sort.Strings(actions)
	fmt.Fprintln(w, "# TYPE evtest_ocpp_calls_total counter")
	for _, a := range actions {
		as := s.Actions[a]
		fmt.Fprintf(w, "evtest_ocpp_calls_total{action=%q,outcome=\"ok\"} %d\n", a, as.OK)
		fmt.Fprintf(w, "evtest_ocpp_calls_total{action=%q,outcome=\"call_error\"} %d\n", a, as.CallErrors)
		fmt.Fprintf(w, "evtest_ocpp_calls_total{action=%q,outcome=\"timeout\"} %d\n", a, as.Timeouts)
		fmt.Fprintf(w, "evtest_ocpp_calls_total{action=%q,outcome=\"conn_lost\"} %d\n", a, as.ConnLost)
	}
	fmt.Fprintln(w, "# TYPE evtest_ocpp_latency_ms summary")
	for _, a := range actions {
		l := s.Actions[a].Latency
		fmt.Fprintf(w, "evtest_ocpp_latency_ms{action=%q,quantile=\"0.5\"} %g\n", a, l.P50Ms)
		fmt.Fprintf(w, "evtest_ocpp_latency_ms{action=%q,quantile=\"0.95\"} %g\n", a, l.P95Ms)
		fmt.Fprintf(w, "evtest_ocpp_latency_ms{action=%q,quantile=\"0.99\"} %g\n", a, l.P99Ms)
		fmt.Fprintf(w, "evtest_ocpp_latency_ms_count{action=%q} %d\n", a, l.Count)
	}
}
