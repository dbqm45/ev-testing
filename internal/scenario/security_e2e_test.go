package scenario

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dbqm45/ev-testing/internal/mockcpms"
	"github.com/dbqm45/ev-testing/internal/pki"
	"github.com/dbqm45/ev-testing/internal/report"
)

// secureMock starts a wss mock CPMS and writes its CA to dir.
func secureMock(t *testing.T, dir string, opts mockcpms.Options, clientCerts bool) (addr string) {
	t.Helper()
	ca, err := pki.NewCA("e2e CA")
	if err != nil {
		t.Fatal(err)
	}
	if err := ca.WriteCA(filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca-key.pem")); err != nil {
		t.Fatal(err)
	}
	cert, _ := ca.IssueServer("127.0.0.1")
	srv := httptest.NewUnstartedServer(mockcpms.New(opts).Handler())
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	if clientCerts {
		srv.TLS.ClientCAs, srv.TLS.ClientAuth = ca.Pool(), tls.RequireAndVerifyClientCert
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "https://")
}

func runDefinition(t *testing.T, yaml string) *report.Result {
	t.Helper()
	def, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	res, err := Run(ctx, def, Options{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// Security profile 2 (wss + Basic auth) with a mixed fleet: wrong
// passwords, password rotation by the CPMS and firmware rollouts with
// failures, with firmware downloaded over https from the mock.
func TestE2ESecurityProfile2AndFirmware(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test")
	}
	dir := t.TempDir()
	addr := secureMock(t, dir, mockcpms.Options{PingInterval: 2 * time.Second, Password: "{id}-e2e-password-123"}, false)
	res := runDefinition(t, fmt.Sprintf(`
name: e2e security
target:
  url: wss://%[1]s/ocpp
  security: { profile: 2, password: "{{.ChargerID}}-e2e-password-123", ca_file: %[2]s/ca.pem }
  commands:
    set_password:    { method: POST, url: "https://%[1]s/api/chargers/{{.ChargerID}}/password" }
    update_firmware: { method: POST, url: "https://%[1]s/api/chargers/{{.ChargerID}}/firmware", body: '{"version":"7.7.7"}' }
fleet:
  chargers: 12
  models: [{ profile: generic-ac-22, protocol: ocpp1.6 }, { profile: generic-dc-50, protocol: ocpp2.0.1 }]
  defaults: { meter_interval: 1s, ping_interval: 2s, call_timeout: 3s, reconnect_max: 2s, boot_delay: 500ms,
              firmware_install_time: 500ms, firmware_download_time: 200ms }
settings: { seed: 3, settle: 500ms }
thresholds:
  max_error_rate: 0%%
scenarios:
  - use: basic_auth_rejected
    params: { percentage: "20%%", duration: 6s }
  - use: password_rotation
    params: { percentage: "20%%" }
  - use: firmware_update
    params: { percentage: "30%%", within: 40s }
  - use: firmware_install_failure
    params: { percentage: "20%%", within: 30s }
  - use: firmware_bricked
    params: { percentage: "10%%", outage: 6s }
  - use: firmware_update_during_charging
    params: { percentage: "20%%", session: 6s }
`, addr, dir))
	requirePass(t, res)
	if res.Protocols["ocpp1.6"] == 0 || res.Protocols["ocpp2.0.1"] == 0 {
		t.Fatalf("expected a mixed fleet, got %v", res.Protocols)
	}
	if res.Metrics.Actions["FirmwareStatusNotification"].OK == 0 {
		t.Fatal("no firmware status reported")
	}
}

// Security profile 3: evtest issues a client certificate per charger from
// the test CA; the mock checks CN = charger id.
func TestE2ESecurityProfile3(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test")
	}
	dir := t.TempDir()
	addr := secureMock(t, dir, mockcpms.Options{PingInterval: 2 * time.Second}, true)
	res := runDefinition(t, fmt.Sprintf(`
name: e2e profile 3
target:
  url: wss://%[1]s/ocpp
  protocol: auto
  security: { profile: 3, ca_file: %[2]s/ca.pem, client_ca: { cert: %[2]s/ca.pem, key: %[2]s/ca-key.pem } }
fleet: { chargers: 5, defaults: { ping_interval: 2s, meter_interval: 1s } }
settings: { seed: 1, settle: 500ms }
scenarios:
  - use: charging_session
    params: { session: 2s }
  - use: basic_auth_rejected
`, addr, dir))
	requirePass(t, res)
	if s := scenarioStatus(res, "basic_auth_rejected"); s != report.Skip {
		t.Fatalf("basic_auth_rejected on profile 3: %s, want SKIP", s)
	}
}
