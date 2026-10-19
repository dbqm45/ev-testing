package scenario

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDoHTTPFailIfAndBasicAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != "secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		// Like SteVe: HTTP 200 with the charger's answer in the body.
		w.Write([]byte(`{"successResponses":[{"chargeBoxId":"` + r.URL.Query().Get("id") + `","response":"Rejected"}]}`))
	}))
	defer srv.Close()
	e := &Engine{api: http.DefaultClient}
	cmd := &HTTPCommand{URL: srv.URL + "/?id={{.ChargerID}}", BasicAuth: "admin:secret"}
	if err := e.doHTTP(context.Background(), cmd, commandVars{ChargerID: "CP1"}); err != nil {
		t.Fatalf("without fail_if the request should pass: %v", err)
	}
	cmd.FailIf = []string{`"response":"Rejected"`}
	if err := e.doHTTP(context.Background(), cmd, commandVars{ChargerID: "CP1"}); err == nil || !strings.Contains(err.Error(), "Rejected") {
		t.Fatalf("fail_if not applied: %v", err)
	}
	cmd.BasicAuth = "admin:wrong"
	if err := e.doHTTP(context.Background(), cmd, commandVars{ChargerID: "CP1"}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401, got %v", err)
	}
}

func TestProvisionPerCharger(t *testing.T) {
	var calls atomic.Int64
	seen := make(chan string, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		seen <- r.URL.Query().Get("tag")
		if calls.Load() == 1 {
			w.WriteHeader(http.StatusUnprocessableEntity) // "exists already" is accepted below
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	def, err := Parse([]byte(`
target:
  url: ws://127.0.0.1:1/ocpp
  provision:
    - name: tags
      for_each: charger
      url: ` + srv.URL + `/?tag={{.ChargerTag}}
      method: POST
      expect_status: [201, 422]
fleet: {chargers: 3, id_tags: [A, B, C]}
suites: [smoke]
`))
	if err != nil {
		t.Fatal(err)
	}
	e, _, err := newEngine(def, Options{})
	if err != nil {
		t.Fatal(err)
	}
	checks := e.provision(context.Background())
	if len(checks) != 1 || checks[0].Status != "PASS" || calls.Load() != 3 {
		t.Fatalf("checks=%+v calls=%d", checks, calls.Load())
	}
	close(seen)
	tags := map[string]bool{}
	for tag := range seen {
		tags[tag] = true
	}
	if !tags["A"] || !tags["B"] || !tags["C"] {
		t.Fatalf("charger tags not used: %v", tags)
	}
}
