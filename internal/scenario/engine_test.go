package scenario

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dbqm45/ev-testing/internal/mockcpms"
	"github.com/dbqm45/ev-testing/internal/report"
)

const e2eDefinition = `
name: e2e
target:
  url: ws://%[1]s/ocpp
  commands:
    remote_start: { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/remote-start", body: '{"idTag":"{{.IDTag}}"}' }
    remote_stop:  { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/remote-stop", body: '{"transactionId":{{.TransactionID}}}' }
    reset:        { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/reset", body: '{"type":"Soft"}' }
fleet:
  chargers: 12
  models: [{ profile: generic-ac-22 }, { profile: generic-dc-50 }]
  defaults: { meter_interval: 1s, ping_interval: 2s, call_timeout: 3s, reconnect_max: 3s }
settings: { seed: 1, settle: 500ms }
thresholds:
  max_error_rate: 0%%
  max_latency_p95: 500ms
scenarios:
  - use: charging_session
    params: { session: 3s }
  - use: authorize_invalid
  - use: unknown_action
  - use: remote_start_stop
    params: { stop_after: 4s }
  - use: remote_reset
  - use: network_loss
    params: { outage: 3s, recovery: 30s }
  - use: hardware_fault
    params: { fault_duration: 2s }
`

func runE2E(t *testing.T, opts mockcpms.Options) *report.Result {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end test")
	}
	srv := httptest.NewServer(mockcpms.New(opts).Handler())
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	def, err := Parse([]byte(fmt.Sprintf(e2eDefinition, addr)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	res, err := Run(ctx, def, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestE2EHealthyCPMSPasses(t *testing.T) {
	res := runE2E(t, mockcpms.Options{PingInterval: 2 * time.Second})
	if res.Status != report.Pass {
		for _, f := range res.Failures() {
			t.Errorf("%s / %s: actual %s, expected %s %s", f.Scenario.Name, f.Check.Name, f.Check.Actual, f.Check.Expected, f.Check.Message)
		}
		t.Fatalf("status %s", res.Status)
	}
	if res.Metrics.Counters["sessions_started"] == 0 || res.Metrics.Actions["MeterValues"].OK == 0 {
		t.Fatalf("no charging traffic recorded: %+v", res.Metrics.Counters)
	}
}

func TestE2ESlowCPMSFails(t *testing.T) {
	res := runE2E(t, mockcpms.Options{PingInterval: 2 * time.Second,
		Slow: map[string]time.Duration{"StopTransaction": 800 * time.Millisecond}})
	if res.Status != report.Fail {
		t.Fatalf("expected FAIL, got %s", res.Status)
	}
	found := false
	for _, f := range res.Failures() {
		if f.Check.Name == "OCPP latency p95" {
			found = true
		}
	}
	if !found {
		t.Fatal("latency regression not reported")
	}
}
