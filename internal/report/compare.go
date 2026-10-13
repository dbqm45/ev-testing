package report

import (
	"fmt"
	"io"
	"sort"

	"github.com/dbqm45/ev-testing/internal/metrics"
	"github.com/dbqm45/ev-testing/internal/units"
)

// Delta is one compared metric.
type Delta struct {
	Scenario    string  `json:"scenario"`
	Metric      string  `json:"metric"`
	Baseline    float64 `json:"baseline"`
	Candidate   float64 `json:"candidate"`
	Change      float64 `json:"change"` // relative, +0.5 = 50% worse
	Unit        string  `json:"unit"`
	Regression  bool    `json:"regression"`
	Improvement bool    `json:"improvement"`
}

// Comparison is the result of differential testing between two runs of the
// same definition, e.g. CPMS v1 vs v2.
type Comparison struct {
	Baseline    string  `json:"baseline"`
	Candidate   string  `json:"candidate"`
	Tolerance   float64 `json:"tolerance"`
	Deltas      []Delta `json:"deltas"`
	Regressions int     `json:"regressions"`
}

// CompareOptions tune noise filtering.
type CompareOptions struct {
	// Tolerance is the allowed relative degradation (0.2 = 20%).
	Tolerance float64
	// MinLatencyDeltaMs ignores latency changes smaller than this.
	MinLatencyDeltaMs float64
}

// Compare diffs two results scenario by scenario. Higher is worse for every
// compared metric.
func Compare(base, cand *Result, o CompareOptions) *Comparison {
	if o.Tolerance <= 0 {
		o.Tolerance = 0.2
	}
	if o.MinLatencyDeltaMs <= 0 {
		o.MinLatencyDeltaMs = 5
	}
	c := &Comparison{Baseline: label(base), Candidate: label(cand), Tolerance: o.Tolerance}
	baseByName := map[string]*ScenarioResult{}
	for _, s := range base.Scenarios {
		baseByName[s.Name] = s
	}
	compareSnap := func(name string, bStatus, cStatus Status, bm, cm metrics.Snapshot) {
		add := func(metric, unit string, b, v, minAbs float64) {
			if b == 0 && v == 0 {
				return
			}
			d := Delta{Scenario: name, Metric: metric, Baseline: b, Candidate: v, Unit: unit}
			if b > 0 {
				d.Change = (v - b) / b
			} else if v > 0 {
				d.Change = 1
			}
			d.Regression = d.Change > o.Tolerance && v-b > minAbs
			d.Improvement = d.Change < -o.Tolerance && b-v > minAbs
			if d.Regression {
				c.Regressions++
			}
			c.Deltas = append(c.Deltas, d)
		}
		if bStatus != cStatus {
			d := Delta{Scenario: name, Metric: fmt.Sprintf("status %s → %s", bStatus, cStatus), Unit: "status"}
			if (bStatus == Pass || bStatus == Warn) && (cStatus == Fail || cStatus == Error) {
				d.Regression = true
				c.Regressions++
			}
			c.Deltas = append(c.Deltas, d)
		}
		add("latency p50", "ms", bm.Latency.P50Ms, cm.Latency.P50Ms, o.MinLatencyDeltaMs)
		add("latency p95", "ms", bm.Latency.P95Ms, cm.Latency.P95Ms, o.MinLatencyDeltaMs)
		add("error rate", "%", bm.ErrorRate*100, cm.ErrorRate*100, 0.05)
		add("failed sessions", "", float64(bm.Counters[metrics.SessionsFailed]), float64(cm.Counters[metrics.SessionsFailed]), 0)
		add("reconnect p95", "ms", bm.Reconnect.P95Ms, cm.Reconnect.P95Ms, 100)
		add("session start p95", "ms", bm.SessionStart.P95Ms, cm.SessionStart.P95Ms, o.MinLatencyDeltaMs)
		actions := make([]string, 0, len(cm.Actions))
		for k := range cm.Actions {
			actions = append(actions, k)
		}
		sort.Strings(actions)
		for _, a := range actions {
			if ba, ok := bm.Actions[a]; ok {
				add(a+" p95", "ms", ba.Latency.P95Ms, cm.Actions[a].Latency.P95Ms, o.MinLatencyDeltaMs)
			}
		}
	}
	compareSnap("(entire run)", base.Status, cand.Status, base.Metrics, cand.Metrics)
	for _, cs := range cand.Scenarios {
		if bs, ok := baseByName[cs.Name]; ok {
			compareSnap(cs.Name, bs.Status, cs.Status, bs.Metrics, cs.Metrics)
		}
	}
	return c
}

func label(r *Result) string {
	if r.TargetVersion != "" {
		return r.TargetVersion
	}
	return r.RunID
}

// WriteComparison prints the comparison; only regressions and notable
// improvements are listed unless verbose is set.
func WriteComparison(w io.Writer, c *Comparison, verbose bool) {
	fmt.Fprintf(w, "Differential test: baseline %s vs candidate %s (tolerance %s)\n\n", c.Baseline, c.Candidate, units.FormatPercent(c.Tolerance))
	fmt.Fprintf(w, "%-28s %-30s %12s %12s %9s\n", "scenario", "metric", "baseline", "candidate", "change")
	for _, d := range c.Deltas {
		notable := d.Regression || d.Improvement || d.Unit == "status"
		if !verbose && !notable {
			continue
		}
		mark := "  "
		if d.Regression {
			mark = "🔴"
		} else if d.Improvement {
			mark = "🟢"
		}
		if d.Unit == "status" {
			fmt.Fprintf(w, "%s %-25s %-30s\n", mark, truncate(d.Scenario, 25), d.Metric)
			continue
		}
		fmt.Fprintf(w, "%s %-25s %-30s %12s %12s %+8.0f%%\n", mark, truncate(d.Scenario, 25), truncate(d.Metric, 30),
			fmtVal(d.Baseline, d.Unit), fmtVal(d.Candidate, d.Unit), d.Change*100)
	}
	if c.Regressions > 0 {
		fmt.Fprintf(w, "\nREGRESSION DETECTED: %d metric(s) degraded beyond tolerance\n", c.Regressions)
	} else {
		fmt.Fprintln(w, "\nNo regression detected")
	}
}

func fmtVal(v float64, unit string) string {
	switch unit {
	case "ms":
		return fmt.Sprintf("%.0f ms", v)
	case "%":
		return fmt.Sprintf("%.2f%%", v)
	}
	return fmt.Sprintf("%.0f", v)
}
