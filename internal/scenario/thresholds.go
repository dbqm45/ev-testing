package scenario

import (
	"fmt"
	"sort"
	"time"

	"github.com/dbqm45/ev-testing/internal/metrics"
	"github.com/dbqm45/ev-testing/internal/report"
	"github.com/dbqm45/ev-testing/internal/units"
)

func ms(v float64) string {
	return (time.Duration(v * float64(time.Millisecond))).Round(time.Millisecond).String()
}

func durMs(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// EvaluateThresholds turns thresholds into checks against a snapshot.
// Thresholds without data (e.g. no reconnects happened) are skipped.
func EvaluateThresholds(t Thresholds, s metrics.Snapshot) []report.Check {
	var checks []report.Check
	add := func(name, expected, actual string, ok bool) {
		st := report.Pass
		if !ok {
			st = report.Fail
		}
		checks = append(checks, report.Check{Name: name, Kind: "threshold", Status: st, Expected: expected, Actual: actual})
	}
	answered := s.Calls - s.ConnLost
	if t.MaxErrorRate != nil && answered > 0 {
		add("OCPP error rate", "≤ "+t.MaxErrorRate.String(),
			fmt.Sprintf("%s (%d errors, %d timeouts / %d calls)", units.FormatPercent(s.ErrorRate), s.CallErrors, s.Timeouts, answered),
			s.ErrorRate <= t.MaxErrorRate.Fraction())
	}
	if t.MaxTimeouts != nil && answered > 0 {
		add("OCPP timeouts", fmt.Sprintf("≤ %d", *t.MaxTimeouts), fmt.Sprint(s.Timeouts), s.Timeouts <= int64(*t.MaxTimeouts))
	}
	if t.MaxLatencyP95 != nil && s.Latency.Count > 0 {
		add("OCPP latency p95", "≤ "+t.MaxLatencyP95.String(), ms(s.Latency.P95Ms), s.Latency.P95Ms <= durMs(*t.MaxLatencyP95))
	}
	if t.MaxLatencyP99 != nil && s.Latency.Count > 0 {
		add("OCPP latency p99", "≤ "+t.MaxLatencyP99.String(), ms(s.Latency.P99Ms), s.Latency.P99Ms <= durMs(*t.MaxLatencyP99))
	}
	if t.MaxReconnectTime != nil && s.Reconnect.Count > 0 {
		add("reconnect time (max)", "≤ "+t.MaxReconnectTime.String(),
			fmt.Sprintf("%s (p95 %s, %d reconnects)", ms(s.Reconnect.MaxMs), ms(s.Reconnect.P95Ms), s.Reconnect.Count),
			s.Reconnect.MaxMs <= durMs(*t.MaxReconnectTime))
	}
	if t.MaxSessionStartP95 != nil && s.SessionStart.Count > 0 {
		add("session start p95 (plug-in → transaction)", "≤ "+t.MaxSessionStartP95.String(), ms(s.SessionStart.P95Ms),
			s.SessionStart.P95Ms <= durMs(*t.MaxSessionStartP95))
	}
	if t.MinSessionSuccessRate != nil {
		if rate := s.SessionSuccessRate(); rate >= 0 {
			add("session success rate", "≥ "+t.MinSessionSuccessRate.String(),
				fmt.Sprintf("%s (%d started, %d failed)", units.FormatPercent(rate), s.Counters[metrics.SessionsStarted], s.Counters[metrics.SessionsFailed]),
				rate >= t.MinSessionSuccessRate.Fraction())
		}
	}
	names := make([]string, 0, len(t.Actions))
	for k := range t.Actions {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		at := t.Actions[name]
		as, ok := s.Actions[name]
		if !ok {
			continue
		}
		if at.MaxLatencyP95 != nil && as.Latency.Count > 0 {
			add(name+" latency p95", "≤ "+at.MaxLatencyP95.String(), ms(as.Latency.P95Ms), as.Latency.P95Ms <= durMs(*at.MaxLatencyP95))
		}
		if at.MaxErrorRate != nil && as.Sent-as.ConnLost > 0 {
			add(name+" error rate", "≤ "+at.MaxErrorRate.String(),
				fmt.Sprintf("%s (%d errors, %d timeouts)", units.FormatPercent(as.ErrorRate), as.CallErrors, as.Timeouts),
				as.ErrorRate <= at.MaxErrorRate.Fraction())
		}
	}
	return checks
}
