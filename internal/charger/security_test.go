package charger

import (
	"context"
	"crypto/tls"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dbqm45/ev-testing/internal/mockcpms"
	"github.com/dbqm45/ev-testing/internal/pki"
)

// tlsMock starts a wss mock CPMS with a certificate from a fresh test CA.
func tlsMock(t *testing.T, opts mockcpms.Options, requireClientCert bool) (*httptest.Server, *pki.CA) {
	t.Helper()
	ca, err := pki.NewCA("test CA")
	if err != nil {
		t.Fatal(err)
	}
	cert, err := ca.IssueServer("127.0.0.1", "localhost")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(mockcpms.New(opts).Handler())
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // expected handshake failures
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	if requireClientCert {
		srv.TLS.ClientCAs, srv.TLS.ClientAuth = ca.Pool(), tls.RequireAndVerifyClientCert
	}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, ca
}

func startSecure(t *testing.T, srv *httptest.Server, id, protocol string, sec Security) *Charger {
	t.Helper()
	scheme := "ws"
	if srv.TLS != nil {
		scheme = "wss"
	}
	c := New(Options{
		ID: id, URL: scheme + strings.TrimPrefix(strings.TrimPrefix(srv.URL, "https"), "http") + "/ocpp/" + id, IDTag: "TAG1",
		RunID: "test", Protocol: protocol, Security: sec,
		Profile: Profile{PingInterval: time.Second, CallTimeout: 2 * time.Second, ReconnectMin: 100 * time.Millisecond, ReconnectMax: 300 * time.Millisecond},
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go c.Run(ctx)
	return c
}

func TestSecurityProfile1BasicAuth(t *testing.T) {
	srv := newMock(t, mockcpms.Options{PingInterval: time.Second, Password: "{id}-0123456789abcdef"})
	good := startSecure(t, srv, "CP1", "", Security{Profile: 1, Password: "CP1-0123456789abcdef"})
	waitFor(t, "boot with the right password", 5*time.Second, good.Online)

	bad := startSecure(t, srv, "CP2", "", Security{Profile: 1, Password: "wrong-password-0000"})
	waitFor(t, "auth_rejected", 5*time.Second, func() bool { return bad.HasEvent("auth_rejected", time.Time{}) })
	if bad.Online() {
		t.Fatal("charger with a wrong password got online")
	}
	bad.SetPassword("CP2-0123456789abcdef")
	waitFor(t, "online after fixing the password", 5*time.Second, bad.Online)
}

func TestSecurityProfile2TLSAndRotation(t *testing.T) {
	for _, protocol := range []string{ProtocolOCPP16, ProtocolOCPP201} {
		t.Run(protocol, func(t *testing.T) {
			srv, ca := tlsMock(t, mockcpms.Options{PingInterval: time.Second, Password: "{id}-0123456789abcdef"}, false)
			c := startSecure(t, srv, "CP1", protocol, Security{Profile: 2, Password: "CP1-0123456789abcdef", TLS: &tls.Config{RootCAs: ca.Pool()}})
			waitFor(t, "online over wss", 5*time.Second, c.Online)

			start := time.Now()
			api := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: ca.Pool()}}}
			resp, err := api.Post(srv.URL+"/api/chargers/CP1/password", "application/json", strings.NewReader(`{"password":"rotated-0123456789abcdef"}`))
			if err != nil || resp.StatusCode != 200 {
				t.Fatalf("password command: %v %v", err, resp)
			}
			waitFor(t, "reconnect with the rotated password", 10*time.Second, func() bool {
				return c.HasEvent("password_changed", start) && c.HasEvent("reconnected", start)
			})
			if c.HasEvent("auth_rejected", start) || c.Password() != "rotated-0123456789abcdef" {
				t.Fatalf("rotation failed: %v", c.Events(start))
			}
			waitFor(t, "security event at the CPMS", 5*time.Second, func() bool {
				return c.HasEvent("security_event:ReconfigurationOfSecurityParameters", start)
			})
		})
	}
}

func TestSecurityProfile2UntrustedServer(t *testing.T) {
	srv, _ := tlsMock(t, mockcpms.Options{PingInterval: time.Second}, false)
	other, _ := pki.NewCA("another CA")
	c := startSecure(t, srv, "CP1", "", Security{Profile: 2, Password: "x", TLS: &tls.Config{RootCAs: other.Pool()}})
	waitFor(t, "tls_failed", 5*time.Second, func() bool { return c.HasEvent("tls_failed", time.Time{}) })
	if c.Online() {
		t.Fatal("connected to an untrusted CPMS")
	}
}

func TestSecurityProfile3ClientCertificate(t *testing.T) {
	srv, ca := tlsMock(t, mockcpms.Options{PingInterval: time.Second}, true)
	cert, _ := ca.IssueClient("CP1", "test CPO")
	c := startSecure(t, srv, "CP1", ProtocolOCPP201, Security{Profile: 3, TLS: &tls.Config{RootCAs: ca.Pool(), Certificates: []tls.Certificate{cert}}})
	waitFor(t, "online with a client certificate", 5*time.Second, c.Online)

	// A certificate issued for another charger is refused.
	wrong, _ := ca.IssueClient("CP9", "test CPO")
	c2 := startSecure(t, srv, "CP2", ProtocolOCPP201, Security{Profile: 3, TLS: &tls.Config{RootCAs: ca.Pool(), Certificates: []tls.Certificate{wrong}}})
	waitFor(t, "auth_rejected for a foreign certificate", 5*time.Second, func() bool { return c2.HasEvent("auth_rejected", time.Time{}) })

	// No certificate at all fails the TLS handshake.
	c3 := startSecure(t, srv, "CP3", ProtocolOCPP201, Security{Profile: 3, TLS: &tls.Config{RootCAs: ca.Pool()}})
	waitFor(t, "connect_failed without a certificate", 5*time.Second, func() bool { return c3.HasEvent("connect_failed", time.Time{}) })
	if c3.Online() {
		t.Fatal("connected without a client certificate")
	}
}
