package scenario

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"text/template"
	"time"

	"github.com/dbqm45/ev-testing/internal/charger"
	"github.com/dbqm45/ev-testing/internal/fleet"
	"github.com/dbqm45/ev-testing/internal/netfault"
	"github.com/dbqm45/ev-testing/internal/report"
	"github.com/dbqm45/ev-testing/internal/units"
)

var netfaultHealthy = netfault.Conditions{}

func (r *run) execute(ctx context.Context, a Action) {
	switch a.Action {
	case "expect":
		r.expect(ctx, a)
		return
	case "exec":
		r.exec(ctx, a)
		return
	case "log":
		r.logf("%s", a.Message)
		return
	case "http":
		if a.Selector.IsZero() {
			r.httpOnce(ctx, a)
			return
		}
	}

	targets, err := r.selectTargets(ctx, a.Selector)
	if err != nil {
		r.addCheck(report.Check{Name: a.Action, Kind: "action", Status: report.Error, Message: err.Error()})
		return
	}
	if a.SaveAs != "" {
		r.mu.Lock()
		r.groups[a.SaveAs] = targets
		r.mu.Unlock()
	}
	r.logf("%s on %d chargers (%s)%s", a.Action, len(targets), a.Selector, describeParams(a))

	switch a.Action {
	case "select":
		return
	case "cpms_command", "http":
		r.perChargerHTTP(ctx, a, targets)
		return
	}

	var gap time.Duration
	if a.Spread > 0 && len(targets) > 1 {
		gap = a.Spread / time.Duration(len(targets)-1)
	}
	var skipped atomic.Int64
	for i, c := range targets {
		if i > 0 && gap > 0 && !sleepUntil(ctx, time.Now().Add(gap)) {
			return
		}
		if !r.apply(ctx, a, c) {
			skipped.Add(1)
		}
	}
	if n := skipped.Load(); n > 0 {
		r.logf("%s skipped on %d chargers (no free connector or not applicable)", a.Action, n)
	}
	if a.Duration > 0 && isRevertible(a.Action) {
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			if !sleepUntil(ctx, time.Now().Add(a.Duration)) {
				return
			}
			for _, c := range targets {
				r.revert(a, c)
			}
			r.logf("%s reverted on %d chargers after %s", a.Action, len(targets), a.Duration)
		}()
	}
}

func isRevertible(action string) bool {
	switch action {
	case "disconnect", "latency", "packet_loss", "bandwidth", "blackhole", "dns_failure", "tls_failure", "fault", "ev_suspend",
		"firmware_fault", "set_password":
		return true
	}
	return false
}

func describeParams(a Action) string {
	var p []string
	if a.Latency > 0 {
		p = append(p, "latency "+a.Latency.String())
	}
	if a.Jitter > 0 {
		p = append(p, "jitter "+a.Jitter.String())
	}
	if a.Loss > 0 {
		p = append(p, "loss "+a.Loss.String())
	}
	if a.Mode != "" {
		p = append(p, "mode "+a.Mode)
	}
	if a.Fault != "" {
		p = append(p, "fault "+a.Fault)
	}
	if a.Duration > 0 {
		p = append(p, "for "+a.Duration.String())
	}
	if a.Command != "" {
		p = append(p, "command "+a.Command)
	}
	if len(p) == 0 {
		return ""
	}
	return " — " + strings.Join(p, ", ")
}

// apply runs a charger level action. It returns false when the action did
// not apply (e.g. no free connector).
func (r *run) apply(ctx context.Context, a Action, c *charger.Charger) bool {
	link := c.Link()
	switch a.Action {
	case "disconnect":
		silent := a.Mode == "silent"
		link.Update(func(n *netfault.Conditions) { n.Down, n.Silent = true, silent })
	case "reconnect":
		link.Update(func(n *netfault.Conditions) { n.Down, n.Silent, n.Blackhole = false, false, false })
	case "clear_network":
		link.Set(netfaultHealthy)
	case "latency":
		link.Update(func(n *netfault.Conditions) { n.Latency, n.Jitter = a.Latency, a.Jitter })
	case "packet_loss":
		link.Update(func(n *netfault.Conditions) { n.Loss = a.Loss.Fraction() })
	case "bandwidth":
		link.Update(func(n *netfault.Conditions) { n.BandwidthKbps = a.BandwidthKbps })
	case "blackhole":
		link.Update(func(n *netfault.Conditions) { n.Blackhole = true })
	case "dns_failure":
		link.Update(func(n *netfault.Conditions) { n.DNSFailure = true })
	case "tls_failure":
		link.Update(func(n *netfault.Conditions) { n.TLSFailure = true })
	case "tcp_reset":
		link.Reset()
	case "flap":
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			interval := a.Interval
			if interval <= 0 {
				interval = 5 * time.Second
			}
			end := time.Now().Add(a.Duration)
			down := true
			for time.Now().Before(end) {
				d := down
				link.Update(func(n *netfault.Conditions) { n.Down, n.Silent = d, d && a.Mode == "silent" })
				down = !down
				if !sleepUntil(ctx, time.Now().Add(interval)) {
					break
				}
			}
			link.Update(func(n *netfault.Conditions) { n.Down, n.Silent = false, false })
		}()
	case "charging_start":
		err := c.StartSession(charger.SessionOptions{ConnectorID: a.Connector, IDTag: a.IDTag, Duration: a.Duration, StartSoC: a.StartSoC})
		if err != nil {
			return false
		}
	case "charging_stop":
		if c.StopSession(a.Connector) == 0 {
			return false
		}
	case "ev_suspend":
		c.SuspendEV(true)
	case "ev_resume":
		c.SuspendEV(false)
	case "fault":
		if err := c.InjectFault(a.Fault, a.Connector); err != nil {
			return false
		}
	case "clear_fault":
		c.ClearFault()
	case "firmware_fault":
		if err := c.InjectFirmwareFault(a.Fault); err != nil {
			return false
		}
	case "clear_firmware_fault":
		c.ClearFirmwareFault()
	case "set_password":
		r.mu.Lock()
		if r.passwords == nil {
			r.passwords = map[string]string{}
		}
		if _, ok := r.passwords[c.ID()]; !ok {
			r.passwords[c.ID()] = c.Password()
		}
		r.mu.Unlock()
		c.SetPassword(a.Password)
	case "reboot":
		mode := a.Mode
		if mode == "" {
			mode = "hard"
		}
		go c.Reboot(mode)
	case "send":
		go c.Send(ctx, a.Message)
	case "probe":
		go c.Probe(ctx, a.Kind)
	}
	c.Mark("action:"+a.Action, describeParams(a))
	return true
}

func (r *run) revert(a Action, c *charger.Charger) {
	link := c.Link()
	switch a.Action {
	case "disconnect":
		link.Update(func(n *netfault.Conditions) { n.Down, n.Silent = false, false })
	case "latency":
		link.Update(func(n *netfault.Conditions) { n.Latency, n.Jitter = 0, 0 })
	case "packet_loss":
		link.Update(func(n *netfault.Conditions) { n.Loss = 0 })
	case "bandwidth":
		link.Update(func(n *netfault.Conditions) { n.BandwidthKbps = 0 })
	case "blackhole":
		link.Update(func(n *netfault.Conditions) { n.Blackhole = false })
	case "dns_failure":
		link.Update(func(n *netfault.Conditions) { n.DNSFailure = false })
	case "tls_failure":
		link.Update(func(n *netfault.Conditions) { n.TLSFailure = false })
	case "fault":
		c.ClearFault()
	case "firmware_fault":
		c.ClearFirmwareFault()
	case "set_password":
		r.mu.Lock()
		pw, ok := r.passwords[c.ID()]
		delete(r.passwords, c.ID())
		r.mu.Unlock()
		if !ok {
			return
		}
		c.SetPassword(pw)
	case "ev_suspend":
		c.SuspendEV(false)
	default:
		return
	}
	c.Mark("revert:"+a.Action, "")
}

// --- expectations ---

func describeExpect(a Action) string {
	e := a.Expect
	ratio := "100%"
	if e.Ratio != nil {
		ratio = e.Ratio.String()
	}
	var s string
	switch {
	case e.Online != nil:
		s = "≥ " + e.Online.String() + " online"
	case e.Offline != nil:
		s = "≥ " + e.Offline.String() + " offline"
	case e.Status != "":
		s = "≥ " + ratio + " with a connector " + e.Status
	case e.Event != "":
		s = "≥ " + ratio + " report event " + e.Event
	case e.NoEvent != "":
		s = "no charger reports event " + e.NoEvent
	case e.MaxQueue != nil:
		s = fmt.Sprintf("≤ %d undelivered transaction messages", *e.MaxQueue)
	}
	if !a.Selector.IsZero() {
		s += " (" + a.Selector.String() + ")"
	}
	if a.Within > 0 {
		s += " within " + a.Within.String()
	}
	return s
}

func (r *run) expect(ctx context.Context, a Action) {
	e := a.Expect
	actionStart := time.Now()
	since := r.start
	if e.Since == "action" {
		since = actionStart
	}
	targets, err := r.selectTargets(ctx, a.Selector)
	name := a.Name
	if name == "" {
		name = "expect " + describeExpect(a)
	}
	if err != nil {
		r.addCheck(report.Check{Name: name, Kind: "expectation", Status: report.Error, Message: err.Error()})
		return
	}
	ratioOf := func(target float64, ok func(*charger.Charger) bool) (float64, bool, []*charger.Charger) {
		var bad []*charger.Charger
		for _, c := range targets {
			if !ok(c) {
				bad = append(bad, c)
			}
		}
		ratio := 1.0
		if len(targets) > 0 {
			ratio = float64(len(targets)-len(bad)) / float64(len(targets))
		}
		return ratio, ratio >= target-1e-9, bad
	}
	want := 1.0
	if e.Ratio != nil {
		want = e.Ratio.Fraction()
	}
	evaluate := func() (actual string, pass bool, bad []*charger.Charger) {
		var ratio float64
		switch {
		case e.Online != nil:
			ratio, pass, bad = ratioOf(e.Online.Fraction(), (*charger.Charger).Online)
			return units.FormatPercent(ratio) + " online", pass, bad
		case e.Offline != nil:
			ratio, pass, bad = ratioOf(e.Offline.Fraction(), func(c *charger.Charger) bool { return !c.Online() })
			return units.FormatPercent(ratio) + " offline", pass, bad
		case e.Status != "":
			ratio, pass, bad = ratioOf(want, func(c *charger.Charger) bool { return c.HasStatus(e.Status) })
			return units.FormatPercent(ratio) + " " + e.Status, pass, bad
		case e.Event != "":
			ratio, pass, bad = ratioOf(want, func(c *charger.Charger) bool { return c.HasEvent(e.Event, since) })
			return fmt.Sprintf("%s reported %s", units.FormatPercent(ratio), e.Event), pass, bad
		case e.NoEvent != "":
			_, _, offenders := ratioOf(1, func(c *charger.Charger) bool { return !c.HasEvent(e.NoEvent, since) })
			return fmt.Sprintf("%d chargers reported %s", len(offenders), e.NoEvent), len(offenders) == 0, offenders
		case e.MaxQueue != nil:
			total := 0
			for _, c := range targets {
				if n := c.QueueLen(); n > 0 {
					total += n
					bad = append(bad, c)
				}
			}
			return fmt.Sprintf("%d undelivered messages", total), total <= *e.MaxQueue, bad
		}
		return "", false, nil
	}

	deadline := actionStart.Add(a.Within)
	var actual string
	var pass bool
	var bad []*charger.Charger
	if e.NoEvent != "" {
		// A negative expectation must hold for the whole window.
		sleepUntil(ctx, deadline)
		actual, pass, bad = evaluate()
	} else {
		for {
			actual, pass, bad = evaluate()
			if pass || !time.Now().Before(deadline) || ctx.Err() != nil {
				break
			}
			sleepUntil(ctx, time.Now().Add(200*time.Millisecond))
		}
		if pass && a.Within > 0 {
			actual += fmt.Sprintf(" after %s", time.Since(actionStart).Round(100*time.Millisecond))
		}
	}
	check := report.Check{Name: name, Kind: "expectation", Status: report.Pass, Expected: describeExpect(a), Actual: actual}
	if !pass {
		check.Status = report.Fail
		if a.Severity == "warn" {
			check.Status = report.Warn
		}
		check.Samples = r.e.samples(bad, r.start)
	}
	r.addCheck(check)
}

// --- CPMS interaction ---

type commandVars struct {
	ChargerID     string
	ChargerTag    string // the charger's own RFID tag (fleet.id_tags)
	IDTag         string
	ConnectorID   int
	TransactionID string // empty while the charger has no confirmed transaction
	Vars          map[string]string
}

func (r *run) perChargerHTTP(ctx context.Context, a Action, targets []*charger.Charger) {
	cmd := a.HTTP
	label := "http " + describeHTTP(a.HTTP)
	if a.Action == "cpms_command" {
		c, ok := r.e.def.Target.Commands[a.Command]
		if !ok {
			r.addCheck(report.Check{Name: "cpms_command " + a.Command, Kind: "action", Status: report.Skip,
				Message: "target.commands." + a.Command + " is not configured"})
			return
		}
		cmd = &c
		label = "cpms_command " + a.Command
	}
	conc := a.Concurrency
	if conc <= 0 {
		conc = 20
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed []*charger.Charger
	var firstErr string
	var gap time.Duration
	if a.Spread > 0 && len(targets) > 1 {
		gap = a.Spread / time.Duration(len(targets)-1)
	}
	for i, c := range targets {
		if i > 0 && gap > 0 && !sleepUntil(ctx, time.Now().Add(gap)) {
			break
		}
		vars := commandVars{ChargerID: c.ID(), ChargerTag: c.IDTag(), IDTag: a.IDTag, ConnectorID: a.Connector, Vars: a.Vars}
		if vars.IDTag == "" {
			vars.IDTag = "REMOTE-" + c.ID()
		}
		for _, cs := range c.Connectors() {
			if cs.TransactionID != "" && (a.Connector == 0 || cs.ID == a.Connector) {
				vars.TransactionID, vars.ConnectorID = cs.TransactionID, cs.ID
				break
			}
		}
		if vars.ConnectorID == 0 {
			vars.ConnectorID = 1
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(c *charger.Charger, vars commandVars) {
			defer func() { <-sem; wg.Done() }()
			err := r.e.doHTTP(ctx, cmd, vars)
			if err != nil {
				c.Mark(a.Action+":"+a.Command+":failed", err.Error())
				mu.Lock()
				failed = append(failed, c)
				if firstErr == "" {
					firstErr = err.Error()
				}
				mu.Unlock()
				return
			}
			c.Mark(a.Action+":"+a.Command+":ok", "")
		}(c, vars)
	}
	wg.Wait()
	check := report.Check{Name: label, Kind: "action", Status: report.Pass,
		Expected: "CPMS API accepts the request for every selected charger",
		Actual:   fmt.Sprintf("%d/%d requests succeeded", len(targets)-len(failed), len(targets))}
	if len(failed) > 0 {
		check.Status = report.Fail
		if a.Severity == "warn" {
			check.Status = report.Warn
		}
		check.Message = "first error: " + firstErr
		check.Samples = r.e.samples(failed, r.start)
	}
	r.addCheck(check)
}

func describeHTTP(c *HTTPCommand) string {
	if c == nil {
		return ""
	}
	m := c.Method
	if m == "" {
		m = "GET"
	}
	return m + " " + c.URL
}

func (r *run) httpOnce(ctx context.Context, a Action) {
	err := r.e.doHTTP(ctx, a.HTTP, commandVars{Vars: a.Vars})
	name := a.Name
	if name == "" {
		name = "http " + describeHTTP(a.HTTP)
	}
	check := report.Check{Name: name, Kind: "action", Status: report.Pass}
	if err != nil {
		check.Status = report.Fail
		if a.Severity == "warn" {
			check.Status = report.Warn
		}
		check.Message = err.Error()
	}
	r.logf("%s: %v", name, errOr(err, "ok"))
	r.addCheck(check)
}

func errOr(err error, ok string) string {
	if err != nil {
		return err.Error()
	}
	return ok
}

func render(name, text string, vars commandVars) (string, error) {
	t, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, vars); err != nil {
		return "", err
	}
	return b.String(), nil
}

func (e *Engine) doHTTP(ctx context.Context, cmd *HTTPCommand, vars commandVars) error {
	url, err := render("url", cmd.URL, vars)
	if err != nil {
		return err
	}
	body, err := render("body", cmd.Body, vars)
	if err != nil {
		return err
	}
	method := strings.ToUpper(cmd.Method)
	if method == "" {
		method = http.MethodPost
		if body == "" {
			method = http.MethodGet
		}
	}
	timeout := cmd.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		return err
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cmd.BasicAuth != "" {
		user, pass, _ := strings.Cut(cmd.BasicAuth, ":")
		req.SetBasicAuth(user, pass)
	}
	for k, v := range cmd.Headers {
		hv, err := render("header", v, vars)
		if err != nil {
			return err
		}
		req.Header.Set(k, hv)
	}
	resp, err := e.api.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	excerpt := strings.TrimSpace(string(respBody))
	if len(excerpt) > 400 {
		excerpt = excerpt[:400] + "…"
	}
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	if len(cmd.ExpectStatus) > 0 {
		ok = slices.Contains(cmd.ExpectStatus, resp.StatusCode)
	}
	if !ok {
		return fmt.Errorf("%s %s → HTTP %d: %s", method, url, resp.StatusCode, excerpt)
	}
	// Central System commands usually echo the charger's answer; treat an
	// explicit rejection as a failure too.
	if bytes.Contains(respBody, []byte(`"status":"Rejected"`)) {
		return fmt.Errorf("%s %s → charger rejected the command: %s", method, url, excerpt)
	}
	for _, bad := range cmd.FailIf {
		if bad != "" && bytes.Contains(respBody, []byte(bad)) {
			return fmt.Errorf("%s %s → response contains %q: %s", method, url, bad, excerpt)
		}
	}
	return nil
}

func (r *run) exec(ctx context.Context, a Action) {
	name := a.Name
	if name == "" {
		name = "exec " + a.Run
	}
	if strings.TrimSpace(a.Run) == "" {
		r.addCheck(report.Check{Name: "exec", Kind: "action", Status: report.Skip, Message: "no command configured"})
		return
	}
	timeout := a.Within
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sh", "-c", a.Run).CombinedOutput()
	r.logf("exec %q: %v", a.Run, errOr(err, "ok"))
	check := report.Check{Name: name, Kind: "action", Status: report.Pass}
	if err != nil {
		check.Status = report.Fail
		if a.Severity == "warn" {
			check.Status = report.Warn
		}
		tail := strings.TrimSpace(string(out))
		if len(tail) > 400 {
			tail = tail[len(tail)-400:]
		}
		check.Message = fmt.Sprintf("%v: %s", err, tail)
	}
	r.addCheck(check)
}

// selectTargets resolves the selector. Groups saved by an action scheduled
// at the same instant may not exist yet, so wait briefly for them.
func (r *run) selectTargets(ctx context.Context, sel fleet.Selector) ([]*charger.Charger, error) {
	if sel.Group != "" {
		deadline := time.Now().Add(3 * time.Second)
		for {
			r.mu.Lock()
			_, ok := r.groups[sel.Group]
			r.mu.Unlock()
			if ok || !time.Now().Before(deadline) || ctx.Err() != nil {
				break
			}
			sleepUntil(ctx, time.Now().Add(50*time.Millisecond))
		}
	}
	r.mu.Lock()
	groups := make(map[string][]*charger.Charger, len(r.groups))
	for k, v := range r.groups {
		groups[k] = v
	}
	r.mu.Unlock()
	return r.e.fleet.Select(sel, groups)
}
