package scenario

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/dbqm45/ev-testing/internal/metrics"
)

// output writes progress lines plus a status line describing the running
// scenario. On a terminal the status line is redrawn in place every second;
// elsewhere (CI logs) it is printed as a regular line every 10 seconds.
type output struct {
	w     io.Writer
	live  bool
	width func() int // terminal width, nil = do not truncate

	mu    sync.Mutex
	shown bool
	last  time.Time
}

const plainStatusEvery = 10 * time.Second

func (o *output) printf(format string, args ...any) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.clearLocked()
	fmt.Fprintf(o.w, format, args...)
}

func (o *output) clearLocked() {
	if o.shown {
		fmt.Fprint(o.w, "\r\033[K")
		o.shown = false
	}
}

func (o *output) status(line string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.live {
		if o.width != nil {
			if w := o.width(); w > 10 {
				if r := []rune(line); len(r) > w-1 {
					line = string(r[:w-2]) + "…"
				}
			}
		}
		fmt.Fprint(o.w, "\r\033[K"+line)
		o.shown = true
		return
	}
	if time.Since(o.last) >= plainStatusEvery {
		fmt.Fprintln(o.w, "  … "+strings.TrimSpace(line))
		o.last = time.Now()
	}
}

func (o *output) clear() {
	o.mu.Lock()
	o.clearLocked()
	o.mu.Unlock()
}

// progressBar renders a fixed width bar for a fraction in 0..1.
func progressBar(f float64, width int) string {
	f = min(max(f, 0), 1)
	n := int(f*float64(width) + 0.5)
	return strings.Repeat("█", n) + strings.Repeat("░", width-n)
}

func clock(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func fitName(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s + strings.Repeat(" ", n-len(r))
}

// watch shows the status line until the returned stop function is called.
// expected is an estimate of the scenario length (0 = unknown); fraction,
// when set, overrides the time based progress (used during bootstrap).
func (e *Engine) watch(ctx context.Context, label string, expected time.Duration, fraction func() float64) func() {
	if e.opts.Progress == io.Discard {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	start := time.Now()
	go func() {
		defer close(done)
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			e.out.status(e.statusLine(label, start, expected, fraction))
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
		e.out.clear()
	}
}

func (e *Engine) statusLine(label string, start time.Time, expected time.Duration, fraction func() float64) string {
	elapsed := time.Since(start)
	var f float64
	var eta string
	switch {
	case fraction != nil:
		f = fraction()
		eta = clock(elapsed)
	case expected > 0:
		f = min(float64(elapsed)/float64(expected), 0.99)
		eta = clock(elapsed) + "/~" + clock(expected)
	default:
		eta = clock(elapsed)
	}
	online, charging, faulted := 0, 0, 0
	for _, c := range e.fleet.Chargers {
		if c.Online() {
			online++
		}
		if c.Charging() {
			charging++
		}
		if c.Faulted() {
			faulted++
		}
	}
	snap := e.hub.Global()
	msgs := snap.Counter(metrics.MessagesSent) + snap.Counter(metrics.MessagesReceived)
	return fmt.Sprintf("Total %3.0f%% │ [%d/%d] %s %s %3.0f%% %s │ online %d/%d · charging %d · faulted %d · msgs %s",
		e.overall(f)*100, e.index, e.total, fitName(label, 22), progressBar(f, 14), f*100, eta,
		online, e.fleet.Size(), charging, faulted, compactCount(msgs))
}

// overall estimates the progress of the whole run from the scenario
// estimates, given the fraction done of the scenario in progress.
func (e *Engine) overall(current float64) float64 {
	var total, done time.Duration
	for i, d := range e.estimates {
		total += d
		switch {
		case i+1 < e.index:
			done += d
		case i+1 == e.index:
			done += time.Duration(float64(d) * min(max(current, 0), 1))
		}
	}
	if total == 0 {
		return 0
	}
	return min(float64(done)/float64(total), 0.99)
}

func compactCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// estimateDuration is an upper bound of a scenario's length used for the
// progress bar: the latest action end, assuming expectations use their whole
// window, plus the settle time.
func (e *Engine) estimateDuration(sc Scenario) time.Duration {
	if sc.Duration > 0 {
		return sc.Duration
	}
	var last time.Duration
	for _, a := range sc.Actions {
		end := a.At + a.Spread
		switch a.Action {
		case "expect":
			end += a.Within
		case "exec", "log", "cpms_command", "http", "select":
		default:
			end += a.Duration
		}
		last = max(last, end)
	}
	return last + e.def.Settings.Settle
}
