package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/dbqm45/ev-testing/internal/mockcpms"
	"github.com/dbqm45/ev-testing/internal/pki"
	"github.com/dbqm45/ev-testing/internal/report"
	"github.com/dbqm45/ev-testing/internal/scenario"
)

// demoDefinition exercises the main features against the bundled mock CPMS.
// %s is replaced with the mock's address.
const demoDefinition = `
name: "evtest demo"
target:
  url: %[7]s://%[1]s/ocpp%[9]s
  version: "%[2]s"
  protocol: %[4]s
  commands:
    remote_start: { method: POST, url: "%[8]s://%[1]s/api/chargers/{{.ChargerID}}/remote-start", body: '{"idTag":"{{.IDTag}}"}' }
    remote_stop:  { method: POST, url: "%[8]s://%[1]s/api/chargers/{{.ChargerID}}/remote-stop", body: '{"transactionId":"{{.TransactionID}}"}' }
    reset:        { method: POST, url: "%[8]s://%[1]s/api/chargers/{{.ChargerID}}/reset", body: '{"type":"Soft"}' }
    base_report:  { method: POST, url: "%[8]s://%[1]s/api/chargers/{{.ChargerID}}/report", body: '{"type":"FullInventory"}' }
    unlock:       { method: POST, url: "%[8]s://%[1]s/api/chargers/{{.ChargerID}}/unlock", body: '{"connectorId":{{.ConnectorID}}}' }
    update_firmware: { method: POST, url: "%[8]s://%[1]s/api/chargers/{{.ChargerID}}/firmware", body: '{"version":"9.0.0"}' }
    set_password: { method: POST, url: "%[8]s://%[1]s/api/chargers/{{.ChargerID}}/password" }
    set_charging_profile: { method: POST, url: "%[8]s://%[1]s/api/chargers/{{.ChargerID}}/charging-profile", body: '{"connectorId":{{.ConnectorID}},"limitW":7400}' }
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
  - use: firmware_update
    params: { within: 60s }
  - use: basic_auth_rejected # security profiles 1 and 2 only (--security)
    params: { duration: 8s }
  - use: password_rotation
`

func cmdDemo(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("demo", flag.ExitOnError)
	buggy := fs.Bool("buggy", false, "run against a degraded CPMS (slow transaction messages, rejected reconnects) to see FAIL")
	chargers := fs.Int("chargers", 50, "number of virtual chargers")
	protocol := fs.String("protocol", "ocpp1.6", "OCPP version of the fleet: ocpp1.6, ocpp2.0.1, auto or mixed (AC on 1.6, DC on 2.0.1)")
	reportDir := fs.String("report-dir", "evtest-report", "report directory")
	security := fs.Int("security", 0, "OCPP security profile: 0 none, 1 Basic auth, 2 TLS + Basic auth, 3 TLS + client certificates")
	fs.Parse(args)
	if *security < 0 || *security > 3 {
		return fail(fmt.Errorf("--security must be 0..3"))
	}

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
	wsScheme, apiScheme, secBlock := "ws", "http", ""
	if *security > 0 {
		dir, err := os.MkdirTemp("", "evtest-demo-pki-")
		if err != nil {
			return fail(err)
		}
		defer os.RemoveAll(dir)
		if wsScheme, apiScheme, secBlock, err = demoSecurity(&opts, *security, dir); err != nil {
			return fail(err)
		}
		ver += fmt.Sprintf(", security profile %d", *security)
	}
	srv := mockcpms.New(opts)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(err)
	}
	hs := &http.Server{Handler: srv.Handler(), TLSConfig: opts.TLS, ErrorLog: log.New(io.Discard, "", 0)}
	if opts.TLS != nil {
		go hs.ServeTLS(ln, "", "")
	} else {
		go hs.Serve(ln)
	}
	defer hs.Close()
	addr := ln.Addr().String()
	fmt.Printf("Started mock CPMS %s on %s\n", ver, addr)

	def, err := scenario.Parse([]byte(fmt.Sprintf(demoDefinition, addr, ver, *chargers, *protocol, acProto, dcProto,
		wsScheme, apiScheme, secBlock)))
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

// demoSecurity sets up the mock for a security profile with a throwaway
// test CA and returns the URL schemes and the target.security block.
func demoSecurity(opts *mockcpms.Options, profile int, dir string) (ws, api, block string, err error) {
	ca, err := pki.NewCA("evtest demo CA")
	if err != nil {
		return "", "", "", err
	}
	caFile, keyFile := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca-key.pem")
	if err := ca.WriteCA(caFile, keyFile); err != nil {
		return "", "", "", err
	}
	const password = "{id}-demo-password"
	sec := fmt.Sprintf("{ profile: %d, password: \"{{.ChargerID}}-demo-password\" }", profile)
	if profile == 1 {
		opts.Password = password
		return "ws", "http", "\n  security: " + sec, nil
	}
	cert, err := ca.IssueServer("127.0.0.1", "localhost")
	if err != nil {
		return "", "", "", err
	}
	opts.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	if profile == 2 {
		opts.Password = password
		sec = fmt.Sprintf("{ profile: 2, password: \"{{.ChargerID}}-demo-password\", ca_file: %q }", caFile)
	} else {
		opts.TLS.ClientCAs, opts.TLS.ClientAuth = ca.Pool(), tls.RequireAndVerifyClientCert
		sec = fmt.Sprintf("{ profile: 3, ca_file: %q, client_ca: { cert: %q, key: %q } }", caFile, caFile, keyFile)
	}
	return "wss", "https", "\n  security: " + sec, nil
}
