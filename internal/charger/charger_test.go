package charger

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dbqm45/ev-testing/internal/mockcpms"
	"github.com/dbqm45/ev-testing/internal/netfault"
)

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func newTestCharger(t *testing.T) (*Charger, *httptest.Server) {
	return newTestChargerWith(t, "", nil)
}

// newTestChargerWith connects a charger configured with protocol to a mock
// CPMS supporting cpmsProtocols (nil = mock default).
func newTestChargerWith(t *testing.T, protocol string, cpmsProtocols []string) (*Charger, *httptest.Server) {
	srv := newMock(t, mockcpms.Options{PingInterval: time.Second, Protocols: cpmsProtocols})
	return runCharger(t, srv, protocol), srv
}

func newMock(t *testing.T, opts mockcpms.Options) *httptest.Server {
	srv := httptest.NewServer(mockcpms.New(opts).Handler())
	t.Cleanup(srv.Close)
	return srv
}

// runCharger starts charger CP1 against srv and waits until it is online.
func runCharger(t *testing.T, srv *httptest.Server, protocol string) *Charger {
	c := New(Options{
		ID: "CP1", URL: "ws" + strings.TrimPrefix(srv.URL, "http") + "/ocpp/CP1", IDTag: "TAG1", RunID: "test", Protocol: protocol,
		Profile: Profile{MeterInterval: 200 * time.Millisecond, PingInterval: time.Second, CallTimeout: 2 * time.Second,
			ReconnectMin: 100 * time.Millisecond, ReconnectMax: 300 * time.Millisecond},
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go c.Run(ctx)
	waitFor(t, "boot", 5*time.Second, c.Online)
	return c
}

func TestSessionLifecycle(t *testing.T) {
	c, _ := newTestCharger(t)
	start := time.Now()
	if err := c.StartSession(SessionOptions{Duration: time.Second}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "tx_stopped", 5*time.Second, func() bool { return c.HasEvent("tx_stopped", start) })
	for _, ev := range []string{"authorize_accepted", "tx_started", "status:Charging", "meter_values_ok", "status:Finishing"} {
		if !c.HasEvent(ev, start) {
			t.Errorf("missing event %s", ev)
		}
	}
	waitFor(t, "Available", 3*time.Second, func() bool { return c.HasStatus("Available") && !c.Charging() })
}

func TestOfflineTransactionIsQueuedAndDelivered(t *testing.T) {
	c, srv := newTestCharger(t)
	start := time.Now()
	c.Link().Set(netfault.Conditions{Down: true})
	waitFor(t, "offline", 3*time.Second, func() bool { return !c.Online() })

	if err := c.StartSession(SessionOptions{Duration: 500 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "offline session to end", 5*time.Second, func() bool { return c.HasEvent("tx_stopped", start) })
	if !c.HasEvent("authorize_offline", start) || c.QueueLen() == 0 {
		t.Fatalf("expected local authorization and queued messages, queue=%d", c.QueueLen())
	}

	c.Link().Set(netfault.Conditions{})
	waitFor(t, "queue flush", 10*time.Second, func() bool { return c.QueueLen() == 0 && c.HasEvent("queue_flushed", start) })
	if !c.HasEvent("tx_confirmed", start) {
		t.Fatal("offline StartTransaction never got a transaction id")
	}
	// The CPMS must have closed the transaction again.
	resp, err := http.Get(srv.URL + "/api/transactions")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var txs []map[string]any
	json.NewDecoder(resp.Body).Decode(&txs)
	if len(txs) != 0 {
		t.Fatalf("CPMS still has open transactions: %v", txs)
	}
}

func TestRemoteStartAndFault(t *testing.T) {
	c, srv := newTestCharger(t)
	start := time.Now()
	resp, err := http.Post(srv.URL+"/api/chargers/CP1/remote-start", "application/json", strings.NewReader(`{"idTag":"R1"}`))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("remote start: %v %v", err, resp)
	}
	waitFor(t, "remote tx", 5*time.Second, c.Charging)
	if err := c.InjectFault("ground_fault", 0); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "fault stops tx", 5*time.Second, func() bool { return !c.Charging() && c.HasStatus("Faulted") })
	if !c.HasEvent("received:RemoteStartTransaction", start) || !c.HasEvent("command:remote_start", start) {
		t.Fatal("RemoteStartTransaction not recorded")
	}
	c.ClearFault()
	waitFor(t, "available after clear", 3*time.Second, func() bool { return c.HasStatus("Available") && !c.Faulted() })
}

// A CPMS initiated reset must count as a reconnect (regression found while
// testing against SteVe).
func TestRemoteResetReconnects(t *testing.T) {
	c, srv := newTestCharger(t)
	start := time.Now()
	resp, err := http.Post(srv.URL+"/api/chargers/CP1/reset", "application/json", strings.NewReader(`{"type":"Soft"}`))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("reset: %v %v", err, resp)
	}
	waitFor(t, "reconnected event", 10*time.Second, func() bool { return c.HasEvent("reconnected", start) })
	if !c.HasEvent("reboot", start) {
		t.Fatal("reboot not recorded")
	}
}
