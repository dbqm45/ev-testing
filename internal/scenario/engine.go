package scenario

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dbqm45/ev-testing/internal/charger"
	"github.com/dbqm45/ev-testing/internal/fleet"
	"github.com/dbqm45/ev-testing/internal/metrics"
	"github.com/dbqm45/ev-testing/internal/report"
	"github.com/dbqm45/ev-testing/internal/units"
)

// Options configure a run.
type Options struct {
	Logger *slog.Logger
	// Progress receives human readable progress lines (nil = silent).
	Progress io.Writer
	// Live redraws a status line with a progress bar in place; use it when
	// Progress is a terminal. Otherwise the status is printed every 10s.
	Live bool
	// Width returns the terminal width so the live status line never wraps.
	Width func() int
	// MetricsAddr exposes live Prometheus metrics (e.g. ":9464").
	MetricsAddr string
	// Tracer records every OCPP frame.
	Tracer charger.Tracer
	// Only runs scenarios whose name contains one of these strings.
	Only []string
}

// Engine executes one definition.
type Engine struct {
	def   *Definition
	opts  Options
	hub   *metrics.Hub
	fleet *fleet.Fleet
	runID string
	out   *output
	index int // 1-based number of the scenario in progress
	total int // number of scenarios including the bootstrap
	// estimates[i] is the expected length of scenario i+1 (bootstrap first),
	// used for the overall progress percentage.
	estimates []time.Duration
	// api calls target.commands and provisioning; it trusts
	// target.security.ca_file in addition to the system roots.
	api *http.Client
}

func newRunID() string {
	return "evt" + strconv.FormatInt(time.Now().Unix()%1_000_000_000, 36) + strconv.Itoa(rand.IntN(100))
}

// newEngine resolves the scenarios and builds the (not yet connected) fleet.
func newEngine(def *Definition, opts Options) (*Engine, []Scenario, error) {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	if opts.Progress == nil {
		opts.Progress = io.Discard
	}
	scenarios, err := def.Resolve()
	if err != nil {
		return nil, nil, err
	}
	if len(opts.Only) > 0 {
		var filtered []Scenario
		for _, sc := range scenarios {
			for _, o := range opts.Only {
				if strings.Contains(sc.Name, o) || sc.ID == o {
					filtered = append(filtered, sc)
					break
				}
			}
		}
		if len(filtered) == 0 {
			return nil, nil, fmt.Errorf("--only %v matched no scenario", opts.Only)
		}
		scenarios = filtered
	}

	e := &Engine{def: def, opts: opts, hub: metrics.NewHub(), runID: newRunID(),
		out: &output{w: opts.Progress, live: opts.Live, width: opts.Width}, total: len(scenarios) + 1}
	e.estimates = append(e.estimates, def.Fleet.RampUp+5*time.Second)
	for _, sc := range scenarios {
		e.estimates = append(e.estimates, e.estimateDuration(sc))
	}
	if e.api, err = apiClient(def.Target.Security); err != nil {
		return nil, nil, err
	}
	e.fleet, err = fleet.New(def.Fleet, fleet.Target{URL: def.Target.URL, Protocol: def.Target.Protocol, Headers: def.Target.Headers,
		Security: def.Target.Security},
		e.hub, e.runID, def.Settings.Seed, opts.Tracer)
	if err != nil {
		return nil, nil, err
	}
	return e, scenarios, nil
}

// Run executes a definition and returns its result. Errors are returned for
// setup problems only; test failures are reported in the result.
func Run(ctx context.Context, def *Definition, opts Options) (*report.Result, error) {
	e, scenarios, err := newEngine(def, opts)
	if err != nil {
		return nil, err
	}
	opts = e.opts
	if opts.MetricsAddr != "" {
		stop, err := e.serveMetrics(opts.MetricsAddr)
		if err != nil {
			return nil, err
		}
		defer stop()
	}

	res := &report.Result{
		Name: def.Name, RunID: e.runID, Target: def.Target.URL, TargetVersion: def.Target.Version,
		Protocol: def.Target.Protocol, StartedAt: time.Now(), Chargers: e.fleet.Size(), Models: e.fleet.Models(),
		Labels: def.Labels,
	}
	e.progress("▶ %s — %d virtual chargers → %s (run %s)\n", def.Name, e.fleet.Size(), def.Target.URL, e.runID)

	provisioning := e.provision(ctx)
	boot := e.bootstrap(ctx, provisioning)
	res.Scenarios = append(res.Scenarios, boot)
	fleetDown := e.fleet.OnlineRatio(nil) == 0

	for _, sc := range scenarios {
		if ctx.Err() != nil {
			break
		}
		if fleetDown {
			res.Scenarios = append(res.Scenarios, &report.ScenarioResult{Name: sc.Name, ID: sc.ID, Category: sc.Category,
				Checks: []report.Check{{Name: "fleet available", Kind: "action", Status: report.Error,
					Message: "not executed: no charger could connect to the CPMS"}}})
			continue
		}
		e.index++
		res.Scenarios = append(res.Scenarios, e.runScenario(ctx, sc))
	}
	e.fleet.Stop()
	res.Metrics = e.hub.Global().Snapshot()
	res.Protocols = e.fleet.Protocols()
	res.Protocol = strings.Join(slices.Sorted(maps.Keys(res.Protocols)), ", ")
	res.DurationSec = time.Since(res.StartedAt).Round(10 * time.Millisecond).Seconds()
	res.Finalize()
	return res, nil
}

func (e *Engine) progress(format string, args ...any) {
	e.out.printf(format, args...)
}

func (e *Engine) serveMetrics(addr string) (func(), error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("metrics listener: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/metrics", func(w http.ResponseWriter, r *http.Request) {
		online, charging := 0, 0
		for _, c := range e.fleet.Chargers {
			if c.Online() {
				online++
			}
			if c.Charging() {
				charging++
			}
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		e.hub.WritePrometheus(w, map[string]float64{
			"chargers": float64(e.fleet.Size()), "chargers_online": float64(online), "chargers_charging": float64(charging),
		})
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	return func() { srv.Close() }, nil
}

func (e *Engine) bootstrap(ctx context.Context, provisioning []report.Check) *report.ScenarioResult {
	sr := &report.ScenarioResult{Name: "fleet_bootstrap", ID: "BOOT-001", Category: "Core",
		Description: "All chargers connect, send BootNotification and StatusNotification and are accepted.", StartedAt: time.Now()}
	e.index = 1
	e.progress("\n▶ [1/%d] fleet_bootstrap\n", e.total)
	e.hub.BeginScope()
	e.fleet.Start(ctx)
	want := e.def.Settings.StartupOnline.Fraction()
	stop := e.watch(ctx, "connecting fleet", 0, func() float64 { return e.fleet.OnlineRatio(nil) / want })
	ok := e.fleet.WaitOnline(ctx, want, e.def.Settings.StartupTimeout+e.def.Fleet.RampUp)
	stop()
	took := time.Since(sr.StartedAt)
	// Give StatusNotifications a moment to complete.
	time.Sleep(500 * time.Millisecond)
	sr.Metrics = e.hub.EndScope()
	ratio := e.fleet.OnlineRatio(nil)
	check := report.Check{Name: "fleet online after bootstrap", Kind: "expectation",
		Expected: fmt.Sprintf("≥ %s online within %s", units.FormatPercent(want), e.def.Settings.StartupTimeout+e.def.Fleet.RampUp),
		Actual:   fmt.Sprintf("%s online after %s", units.FormatPercent(ratio), took.Round(100*time.Millisecond)), Status: report.Pass}
	if !ok {
		check.Status = report.Fail
		check.Samples = e.samples(e.offline(e.fleet.Chargers), sr.StartedAt)
	}
	sr.Checks = append(sr.Checks, provisioning...)
	sr.Checks = append(sr.Checks, check)
	thresholdChecks := EvaluateThresholds(e.def.Thresholds, sr.Metrics)
	for i := range thresholdChecks {
		if thresholdChecks[i].Status == report.Fail {
			thresholdChecks[i].Samples = e.samples(e.suspects(sr.StartedAt), sr.StartedAt)
		}
	}
	sr.Checks = append(sr.Checks, thresholdChecks...)
	sr.DurationSec = took.Round(10 * time.Millisecond).Seconds()
	e.printChecks(sr)
	return sr
}

func (e *Engine) offline(list []*charger.Charger) []*charger.Charger {
	var out []*charger.Charger
	for _, c := range list {
		if !c.Online() {
			out = append(out, c)
		}
	}
	return out
}

func (e *Engine) printChecks(sr *report.ScenarioResult) {
	for _, c := range sr.Checks {
		e.printCheck(c)
	}
	e.printSummary(sr)
}

func (e *Engine) printCheck(c report.Check) {
	icon := map[report.Status]string{report.Pass: "✓", report.Fail: "✗", report.Warn: "!", report.Error: "✗", report.Skip: "-"}[c.Status]
	line := fmt.Sprintf("  %s %s", icon, c.Name)
	if c.Actual != "" {
		line += ": " + c.Actual
	}
	if c.Expected != "" && c.Status != report.Pass {
		line += " (expected " + c.Expected + ")"
	}
	if c.Message != "" && c.Status != report.Pass {
		line += " — " + c.Message
	}
	e.progress("%s\n", line)
}

func (e *Engine) printSummary(sr *report.ScenarioResult) {
	e.progress("  → %s (%.1fs)\n", report.ScenarioStatus(sr.Checks), sr.DurationSec)
}

// run holds the state of one executing scenario.
type run struct {
	e      *Engine
	sc     Scenario
	start  time.Time
	wg     sync.WaitGroup
	mu     sync.Mutex
	groups map[string][]*charger.Charger
	checks []report.Check
	log    []report.LogEntry
	// passwords keeps the original password of chargers changed by
	// set_password, restored when the action is reverted.
	passwords map[string]string
}

func (r *run) addCheck(c report.Check) {
	r.mu.Lock()
	r.checks = append(r.checks, c)
	r.mu.Unlock()
	r.e.printCheck(c) // expectations are reported as soon as they resolve
}

func (r *run) logf(format string, args ...any) {
	r.mu.Lock()
	r.log = append(r.log, report.LogEntry{OffsetSec: time.Since(r.start).Round(10 * time.Millisecond).Seconds(), Message: fmt.Sprintf(format, args...)})
	r.mu.Unlock()
	r.e.opts.Logger.Debug(fmt.Sprintf(format, args...), "scenario", r.sc.Name)
}

func (e *Engine) missingCommands(sc Scenario) []string {
	var missing []string
	for _, req := range sc.Requires {
		if _, ok := e.def.Target.Commands[req]; !ok {
			missing = append(missing, req)
		}
	}
	return missing
}

func (e *Engine) runScenario(ctx context.Context, sc Scenario) *report.ScenarioResult {
	sr := &report.ScenarioResult{Name: sc.Name, ID: sc.ID, Category: sc.Category, Description: sc.Description, StartedAt: time.Now()}
	e.progress("\n▶ [%d/%d] %s", e.index, e.total, sc.Name)
	if sc.Category != "" {
		e.progress(" [%s]", sc.Category)
	}
	e.progress("\n")
	if missing := e.missingCommands(sc); len(missing) > 0 {
		sr.Checks = []report.Check{{Name: "prerequisites", Kind: "action", Status: report.Skip,
			Message: "skipped: target.commands missing " + strings.Join(missing, ", ")}}
		e.printChecks(sr)
		return sr
	}

	if len(sc.SecurityProfiles) > 0 && !slices.Contains(sc.SecurityProfiles, e.def.Target.Security.Profile) {
		sr.Checks = []report.Check{{Name: "prerequisites", Kind: "action", Status: report.Skip,
			Message: fmt.Sprintf("skipped: needs security profile %v, target uses %d", sc.SecurityProfiles, e.def.Target.Security.Profile)}}
		e.printChecks(sr)
		return sr
	}
	if len(sc.Protocols) > 0 {
		spoken := e.fleet.Protocols()
		if !slices.ContainsFunc(sc.Protocols, func(p string) bool { return spoken[p] > 0 }) {
			sr.Checks = []report.Check{{Name: "prerequisites", Kind: "action", Status: report.Skip,
				Message: "skipped: no charger speaks " + strings.Join(sc.Protocols, " or ")}}
			e.printChecks(sr)
			return sr
		}
	}

	r := &run{e: e, sc: sc, start: time.Now(), groups: map[string][]*charger.Charger{}}
	e.hub.BeginScope()
	stop := e.watch(ctx, sc.Name, e.estimateDuration(sc), nil)
	for _, a := range sc.Actions {
		r.wg.Add(1)
		go func(a Action) {
			defer r.wg.Done()
			if !sleepUntil(ctx, r.start.Add(a.At)) {
				return
			}
			r.execute(ctx, a)
		}(a)
	}
	r.wg.Wait()
	// Finish once every action (including timed effects and expectations)
	// is done, unless the scenario asks for a fixed duration.
	if sc.Duration > 0 {
		sleepUntil(ctx, r.start.Add(sc.Duration))
	} else {
		sleepUntil(ctx, time.Now().Add(e.def.Settings.Settle))
	}
	sr.Metrics = e.hub.EndScope()

	sr.Checks = append(sr.Checks, r.checks...)
	thresholdChecks := EvaluateThresholds(e.def.Thresholds.Merge(sc.Thresholds), sr.Metrics)
	for i := range thresholdChecks {
		if thresholdChecks[i].Status == report.Fail {
			thresholdChecks[i].Samples = e.samples(e.suspects(r.start), r.start)
		}
	}
	sr.Checks = append(sr.Checks, thresholdChecks...)
	for _, c := range thresholdChecks {
		e.printCheck(c)
	}
	isolation := *e.def.Settings.Isolation
	if sc.Isolation != nil {
		isolation = *sc.Isolation
	}
	if isolation && ctx.Err() == nil {
		rc := e.recover(ctx, r)
		sr.Checks = append(sr.Checks, rc)
		e.printCheck(rc)
	}
	stop()
	sr.Log = r.log
	sr.DurationSec = time.Since(sr.StartedAt).Round(10 * time.Millisecond).Seconds()
	e.printSummary(sr)
	return sr
}

// recover resets the fleet to a healthy idle state and verifies the CPMS
// lets every charger back in.
func (e *Engine) recover(ctx context.Context, r *run) report.Check {
	start := time.Now()
	for _, c := range e.fleet.Chargers {
		c.Link().Set(netfaultHealthy)
		c.ClearFault()
		c.ClearFirmwareFault()
		c.SuspendEV(false)
		c.StopSession(0)
	}
	r.mu.Lock()
	for id, pw := range r.passwords { // set_password without duration
		if c := e.fleet.Get(id); c != nil {
			c.SetPassword(pw)
		}
	}
	r.passwords = nil
	r.mu.Unlock()
	want := e.def.Settings.StartupOnline.Fraction()
	deadline := start.Add(e.def.Settings.RecoveryTimeout)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		busy := false
		for _, c := range e.fleet.Chargers {
			if c.Charging() || c.QueueLen() > 0 || c.FirmwareBusy() {
				busy = true
				break
			}
		}
		if !busy && e.fleet.OnlineRatio(nil) >= want {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	ratio := e.fleet.OnlineRatio(nil)
	check := report.Check{Name: "fleet recovered after scenario", Kind: "recovery", Status: report.Pass,
		Expected: fmt.Sprintf("≥ %s online within %s once faults are cleared", units.FormatPercent(want), e.def.Settings.RecoveryTimeout),
		Actual:   fmt.Sprintf("%s online after %s", units.FormatPercent(ratio), time.Since(start).Round(100*time.Millisecond))}
	if ratio < want {
		check.Status = report.Fail
		check.Samples = e.samples(e.offline(e.fleet.Chargers), r.start)
	}
	return check
}

// suspects returns chargers whose timeline explains a failed threshold:
// failed connects, timeouts and CALLERRORs first, then slow reconnects.
func (e *Engine) suspects(since time.Time) []*charger.Charger {
	var out []*charger.Charger
	for _, pattern := range []string{"connect_failed", "timeout:*", "call_error:*", "reconnected"} {
		for _, c := range e.fleet.Chargers {
			if len(out) < 3 && c.HasEvent(pattern, since) && !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	return out
}

// samples returns timelines of up to three chargers for failure drill-down.
func (e *Engine) samples(list []*charger.Charger, since time.Time) []report.Sample {
	var out []report.Sample
	for i, c := range list {
		if i == 3 {
			break
		}
		events := c.Events(since)
		if len(events) > 40 {
			events = events[len(events)-40:]
		}
		s := report.Sample{ChargerID: c.ID(), Model: c.Profile().Name, State: c.State().String()}
		for _, ev := range events {
			detail := ev.Detail
			if len(detail) > 160 {
				detail = detail[:157] + "..."
			}
			s.Timeline = append(s.Timeline, report.TimelineEvent{
				OffsetSec: ev.At.Sub(since).Round(time.Millisecond).Seconds(), Type: ev.Type, Detail: detail})
		}
		out = append(out, s)
	}
	return out
}

func sleepUntil(ctx context.Context, t time.Time) bool {
	d := time.Until(t)
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// apiClient is the HTTP client for the CPMS API. A CPMS test environment
// often uses one private CA for OCPP and its API, so target.security.ca_file
// is trusted for both.
func apiClient(sec fleet.SecuritySpec) (*http.Client, error) {
	if sec.CAFile == "" && !sec.InsecureSkipVerify {
		return http.DefaultClient, nil
	}
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if sec.CAFile != "" {
		data, err := os.ReadFile(sec.CAFile)
		if err != nil {
			return nil, fmt.Errorf("target.security.ca_file: %w", err)
		}
		if !roots.AppendCertsFromPEM(data) {
			return nil, fmt.Errorf("target.security.ca_file: %s contains no PEM certificate", sec.CAFile)
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{RootCAs: roots, InsecureSkipVerify: sec.InsecureSkipVerify}
	return &http.Client{Transport: tr}, nil
}
