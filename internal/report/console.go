package report

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/dbqm45/ev-testing/internal/units"
)

func icon(s Status) string {
	switch s {
	case Pass:
		return "✅"
	case Fail, Error:
		return "❌"
	case Warn:
		return "⚠️ "
	case Skip:
		return "⏭ "
	}
	return "  "
}

func humanCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// WriteConsole prints the run summary as a compact text dashboard.
func WriteConsole(w io.Writer, r *Result) {
	line := strings.Repeat("─", 72)
	title := r.Name
	if r.TargetVersion != "" {
		title += " · CPMS " + r.TargetVersion
	}
	fmt.Fprintf(w, "\n┌%s┐\n", line)
	fmt.Fprintf(w, "│ %-56s %13s │\n", truncate(title, 56), icon(r.Status)+" "+string(r.Status))
	fmt.Fprintf(w, "├%s┤\n", line)
	msgs := r.Metrics.Counters["messages_sent"] + r.Metrics.Counters["messages_received"]
	fmt.Fprintf(w, "│ %-22s %-47s │\n", "Virtual chargers", fmt.Sprint(r.Chargers))
	if len(r.Protocols) > 0 {
		var parts []string
		for _, p := range slices.Sorted(maps.Keys(r.Protocols)) {
			parts = append(parts, fmt.Sprintf("%s × %d", p, r.Protocols[p]))
		}
		fmt.Fprintf(w, "│ %-22s %-47s │\n", "OCPP protocol", strings.Join(parts, ", "))
	}
	fmt.Fprintf(w, "│ %-22s %-47s │\n", "Test duration", (time.Duration(r.DurationSec * float64(time.Second))).Round(time.Second).String())
	fmt.Fprintf(w, "│ %-22s %-47s │\n", "OCPP messages", humanCount(msgs))
	fmt.Fprintf(w, "│ %-22s %-47s │\n", "OCPP latency p50/p95", fmt.Sprintf("%.0f ms / %.0f ms", r.Metrics.Latency.P50Ms, r.Metrics.Latency.P95Ms))
	fmt.Fprintf(w, "│ %-22s %-47s │\n", "OCPP error rate", units.FormatPercent(r.Metrics.ErrorRate))
	fmt.Fprintf(w, "├%s┤\n", line)
	for _, c := range r.Categories {
		bar := scoreBar(c.Score, 20)
		fmt.Fprintf(w, "│ %-22s %s %6s  (%d/%d) %13s│\n", truncate(c.Name, 22), bar, units.FormatPercent(c.Score), c.Passed, c.Total, "")
	}
	fmt.Fprintf(w, "├%s┤\n", line)
	for _, s := range r.Scenarios {
		fmt.Fprintf(w, "│ %s %-50s %6.1fs %8s │\n", icon(s.Status), truncate(s.Name, 50), s.DurationSec, s.Status)
	}
	fails := r.Failures()
	if len(fails) > 0 {
		fmt.Fprintf(w, "├%s┤\n", line)
		fmt.Fprintf(w, "│ %-70s │\n", "FAILURES")
		for _, f := range fails {
			fmt.Fprintf(w, "│ 🔴 %-67s │\n", truncate(f.Scenario.Name+": "+f.Check.Name, 67))
			if f.Check.Actual != "" {
				fmt.Fprintf(w, "│    %-67s │\n", truncate("actual:   "+f.Check.Actual, 67))
			}
			if f.Check.Expected != "" {
				fmt.Fprintf(w, "│    %-67s │\n", truncate("expected: "+f.Check.Expected, 67))
			}
			if f.Check.Message != "" {
				fmt.Fprintf(w, "│    %-67s │\n", truncate(f.Check.Message, 67))
			}
		}
	}
	fmt.Fprintf(w, "└%s┘\n", line)
	for _, f := range fails {
		for _, s := range f.Check.Samples {
			fmt.Fprintf(w, "\n%s · %s\n  Charger: %s (%s, now %s)\n  Timeline:\n", f.Scenario.Name, f.Check.Name, s.ChargerID, s.Model, s.State)
			for _, ev := range s.Timeline {
				fmt.Fprintf(w, "    %7.2fs  %-36s %s\n", ev.OffsetSec, ev.Type, truncate(ev.Detail, 80))
			}
			break // one sample per failure keeps the console readable
		}
	}
}

func scoreBar(score float64, width int) string {
	n := int(score*float64(width) + 0.5)
	return strings.Repeat("█", n) + strings.Repeat("░", width-n)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// WriteActionTable prints per OCPP action statistics.
func WriteActionTable(w io.Writer, r *Result) {
	names := make([]string, 0, len(r.Metrics.Actions))
	for k := range r.Metrics.Actions {
		names = append(names, k)
	}
	sort.Strings(names)
	fmt.Fprintf(w, "\n%-24s %9s %8s %8s %8s %9s %9s %9s\n", "OCPP action", "sent", "errors", "timeout", "lost", "p50 ms", "p95 ms", "p99 ms")
	for _, n := range names {
		a := r.Metrics.Actions[n]
		fmt.Fprintf(w, "%-24s %9d %8d %8d %8d %9.1f %9.1f %9.1f\n", n, a.Sent, a.CallErrors, a.Timeouts, a.ConnLost, a.Latency.P50Ms, a.Latency.P95Ms, a.Latency.P99Ms)
	}
}
