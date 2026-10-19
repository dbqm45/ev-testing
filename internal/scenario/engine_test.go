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
  protocol: %[2]s
  commands:
    remote_start: { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/remote-start", body: '{"idTag":"{{.IDTag}}"}' }
    remote_stop:  { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/remote-stop", body: '{"transactionId":"{{.TransactionID}}"}' }
    reset:        { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/reset", body: '{"type":"Soft"}' }
    base_report:  { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/report", body: '{"type":"FullInventory"}' }
fleet:
  chargers: 12
  models: %[3]s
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
  - use: missing_required_fields
  - use: malformed_frame
  - use: invalid_payload
  - use: remote_start_stop
    params: { stop_after: 4s }
  - use: remote_reset
  - use: base_report
    params: { percentage: "50%%" }
  - use: network_loss
    params: { outage: 3s, recovery: 30s }
  - use: hardware_fault
    params: { fault_duration: 2s }
`

const defaultModels = "[{ profile: generic-ac-22 }, { profile: generic-dc-50 }]"

func runE2E(t *testing.T, opts mockcpms.Options) *report.Result {
	t.Helper()
	return runE2EWith(t, opts, "ocpp1.6", defaultModels)
}

func runE2EWith(t *testing.T, opts mockcpms.Options, protocol, models string) *report.Result {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end test")
	}
	srv := httptest.NewServer(mockcpms.New(opts).Handler())
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	def, err := Parse([]byte(fmt.Sprintf(e2eDefinition, addr, protocol, models)))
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

func requirePass(t *testing.T, res *report.Result) {
	t.Helper()
	if res.Status != report.Pass {
		for _, f := range res.Failures() {
			t.Errorf("%s / %s: actual %s, expected %s %s", f.Scenario.Name, f.Check.Name, f.Check.Actual, f.Check.Expected, f.Check.Message)
			for _, s := range f.Check.Samples {
				t.Logf("  %s (%s, %s): %+v", s.ChargerID, s.Model, s.State, s.Timeline)
			}
		}
		t.Fatalf("status %s", res.Status)
	}
}

func TestE2EHealthyCPMSPasses(t *testing.T) {
	res := runE2E(t, mockcpms.Options{PingInterval: 2 * time.Second})
	requirePass(t, res)
	if s := scenarioStatus(res, "base_report"); s != report.Skip {
		t.Fatalf("base_report on an OCPP 1.6 fleet: %s, want SKIP", s)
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

func TestE2EOCPP201Passes(t *testing.T) {
	res := runE2EWith(t, mockcpms.Options{PingInterval: 2 * time.Second}, "ocpp2.0.1", defaultModels)
	requirePass(t, res)
	if res.Protocol != "ocpp2.0.1" || res.Metrics.Actions["TransactionEvent"].OK == 0 || res.Metrics.Actions["StartTransaction"].Sent > 0 {
		t.Fatalf("expected OCPP 2.0.1 traffic only: protocol %q, actions %v", res.Protocol, res.Metrics.Actions)
	}
	if res.Metrics.Actions["NotifyReport"].OK == 0 {
		t.Fatal("no device model report sent")
	}
}

// A mixed fleet: one model pinned to each version and one negotiating.
func TestE2EMixedFleetPasses(t *testing.T) {
	models := "[{ profile: generic-ac-22, protocol: ocpp1.6 }, { profile: generic-dc-50, protocol: ocpp2.0.1 }, { profile: generic-ac-11, protocol: auto }]"
	res := runE2EWith(t, mockcpms.Options{PingInterval: 2 * time.Second, Protocols: []string{"ocpp1.6", "ocpp2.0.1"}}, "ocpp1.6", models)
	requirePass(t, res)
	if res.Protocols["ocpp1.6"] == 0 || res.Protocols["ocpp2.0.1"] == 0 {
		t.Fatalf("expected both versions in the fleet, got %v", res.Protocols)
	}
}

func scenarioStatus(res *report.Result, name string) report.Status {
	for _, sc := range res.Scenarios {
		if sc.Name == name {
			return sc.Status
		}
	}
	return ""
}
