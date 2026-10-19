package report

import (
	"strings"
	"testing"

	"github.com/dbqm45/ev-testing/internal/metrics"
)

func sampleResult(status Status, p95 float64) *Result {
	r := &Result{Name: "smoke", TargetVersion: "5.4.0", RunID: "evt1", Target: "wss://cpms/ocpp", Chargers: 20,
		Protocols: map[string]int{"ocpp1.6": 12, "ocpp2.0.1": 8},
		Scenarios: []*ScenarioResult{
			{Name: "heartbeat", Category: "Core", Checks: []Check{{Name: "heartbeat answered", Status: Pass}},
				Metrics: metrics.Snapshot{Latency: metrics.HistSnapshot{P95Ms: p95}}},
			{Name: "network_loss", Category: "Connectivity", Checks: []Check{{Name: "reconnect | fast", Status: status,
				Actual: "80% online", Expected: "≥ 100% online",
				Samples: []Sample{{ChargerID: "EVT-00003", Model: "ac22", Timeline: []TimelineEvent{{OffsetSec: 1.5, Type: "disconnected"}}}}}}},
		}}
	r.Metrics.Latency.P95Ms = p95
	r.Finalize()
	return r
}

func TestWriteMarkdown(t *testing.T) {
	var b strings.Builder
	WriteMarkdown(&b, sampleResult(Fail, 40), nil, MarkdownOptions{ReportURL: "https://ci/run/1"})
	out := b.String()
	for _, want := range []string{MarkdownMarker, "evtest: FAIL — smoke · CPMS 5.4.0", "ocpp1.6 × 12, ocpp2.0.1 × 8",
		"### Failures (1)", `reconnect \| fast`, "Timeline of EVT-00003", "[full report](https://ci/run/1)", "❌ Connectivity"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Compared with") {
		t.Error("comparison section without a baseline")
	}
}

func TestWriteMarkdownComparison(t *testing.T) {
	base, cand := sampleResult(Pass, 40), sampleResult(Fail, 400)
	base.TargetVersion = "5.3.0"
	var b strings.Builder
	WriteMarkdown(&b, cand, Compare(base, cand, CompareOptions{}), MarkdownOptions{})
	out := b.String()
	for _, want := range []string{"## 🔴 evtest: FAIL, ", "regression(s) vs 5.3.0", "### Compared with 5.3.0", "🔴", "status PASS → FAIL"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary misses %q:\n%s", want, out)
		}
	}
}
