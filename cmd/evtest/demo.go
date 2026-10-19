package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/dbqm45/ev-testing/internal/mockcpms"
	"github.com/dbqm45/ev-testing/internal/report"
	"github.com/dbqm45/ev-testing/internal/scenario"
)

// demoDefinition exercises the main features against the bundled mock CPMS.
// %s is replaced with the mock's address.
const demoDefinition = `
name: "evtest demo"
target:
  url: ws://%[1]s/ocpp
  version: "%[2]s"
  protocol: %[4]s
  commands:
    remote_start: { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/remote-start", body: '{"idTag":"{{.IDTag}}"}' }
    remote_stop:  { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/remote-stop", body: '{"transactionId":"{{.TransactionID}}"}' }
    reset:        { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/reset", body: '{"type":"Soft"}' }
    base_report:  { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/report", body: '{"type":"FullInventory"}' }
    unlock:       { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/unlock", body: '{"connectorId":{{.ConnectorID}}}' }
    set_charging_profile: { method: POST, url: "http://%[1]s/api/chargers/{{.ChargerID}}/charging-profile", body: '{"connectorId":{{.ConnectorID}},"limitW":7400}' }
fleet:
  chargers: %[3]d
  ramp_up: 2s
  models:
    - { profile: generic-ac-22, weight: 70%[5]s }
    - { profile: generic-dc-150, weight: 30%[6]s }
  defaults:
    meter_interval: 2s
    ping_interval: 3s
    call_timeout: 5s
    reconnect_max: 5s
settings:
  seed: 42
thresholds:
  max_error_rate: 1%%
  max_latency_p95: 1s
  max_reconnect_time: 15s
suites: [smoke]
scenarios:
  - use: remote_start_stop
    params: { stop_after: 8s }
  - use: network_loss
    params: { outage: 6s }
  - use: silent_network_loss
    params: { outage: 12s, recovery: 60s }
  - use: hardware_fault
    params: { fault_duration: 5s }
  - use: base_report        # OCPP 2.0.1 only, skipped on a 1.6 fleet
`

func cmdDemo(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("demo", flag.ExitOnError)
	buggy := fs.Bool("buggy", false, "run against a degraded CPMS (slow transaction messages, rejected reconnects) to see FAIL")
	chargers := fs.Int("chargers", 50, "number of virtual chargers")
	protocol := fs.String("protocol", "ocpp1.6", "OCPP version of the fleet: ocpp1.6, ocpp2.0.1, auto or mixed (AC on 1.6, DC on 2.0.1)")
	reportDir := fs.String("report-dir", "evtest-report", "report directory")
	fs.Parse(args)

	opts := mockcpms.Options{HeartbeatInterval: 30, PingInterval: 5 * time.Second}
	ver := "mock-1.0 (healthy)"
	if *buggy {
		ver = "mock-1.1 (buggy)"
		// Slow transaction handling: StopTransaction (1.6) / TransactionEvent (2.0.1).
		opts.Slow = map[string]time.Duration{"StopTransaction": 1500 * time.Millisecond, "TransactionEvent": 1500 * time.Millisecond}
		opts.RejectDuplicate = true
		opts.PingInterval = 30 * time.Second
	}
	var acProto, dcProto string
	if *protocol == "mixed" {
		*protocol, acProto, dcProto = "ocpp1.6", ", protocol: ocpp1.6", ", protocol: ocpp2.0.1"
	}
	srv := mockcpms.New(opts)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(err)
	}
	hs := &http.Server{Handler: srv.Handler()}
	go hs.Serve(ln)
	defer hs.Close()
	addr := ln.Addr().String()
	fmt.Printf("Started mock CPMS %s on %s\n", ver, addr)

	def, err := scenario.Parse([]byte(fmt.Sprintf(demoDefinition, addr, ver, *chargers, *protocol, acProto, dcProto)))
	if err != nil {
		return fail(err)
	}
	live, width := terminal()
	res, err := scenario.Run(ctx, def, scenario.Options{Progress: os.Stdout, Logger: newLogger(false), Live: live, Width: width})
	if err != nil {
		return fail(err)
	}
	report.WriteConsole(os.Stdout, res)
	if err := writeReports(*reportDir, res); err != nil {
		return fail(err)
	}
	fmt.Printf("\nReports: %s/{report.html,junit.xml,result.json}\n", *reportDir)
	return statusCode(res.Status)
}
