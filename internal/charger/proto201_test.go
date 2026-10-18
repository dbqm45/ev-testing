package charger

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dbqm45/ev-testing/internal/netfault"
)

func openTransactions(t *testing.T, base string) []map[string]any {
	t.Helper()
	resp, err := http.Get(base + "/api/transactions")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var txs []map[string]any
	json.NewDecoder(resp.Body).Decode(&txs)
	return txs
}

func TestProtocolNegotiation(t *testing.T) {
	for _, tc := range []struct {
		name, protocol string
		cpms           []string
		want           string
	}{
		{"default is 1.6", "", nil, ProtocolOCPP16},
		{"2.0.1", "ocpp2.0.1", nil, ProtocolOCPP201},
		{"auto prefers 2.0.1", "auto", nil, ProtocolOCPP201},
		{"auto falls back to 1.6", "auto", []string{"ocpp1.6"}, ProtocolOCPP16},
		{"CPMS preference wins", "auto", []string{"ocpp1.6", "ocpp2.0.1"}, ProtocolOCPP16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestChargerWith(t, tc.protocol, tc.cpms)
			if c.Protocol() != tc.want {
				t.Fatalf("negotiated %s, want %s", c.Protocol(), tc.want)
			}
		})
	}
}

func TestOffer(t *testing.T) {
	if _, err := Offer("ocpp1.5"); err == nil {
		t.Fatal("ocpp1.5 accepted")
	}
	got, _ := Offer("auto")
	if strings.Join(got, ",") != "ocpp2.0.1,ocpp1.6" {
		t.Fatalf("auto offers %v", got)
	}
}

func TestSessionLifecycle201(t *testing.T) {
	c, srv := newTestChargerWith(t, ProtocolOCPP201, nil)
	start := time.Now()
	if err := c.StartSession(SessionOptions{Duration: time.Second}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "transaction at the CPMS", 3*time.Second, func() bool { return len(openTransactions(t, srv.URL)) == 1 })
	id := openTransactions(t, srv.URL)[0]["transaction_id"].(string)
	if len(id) != 36 || c.Connectors()[0].TransactionID != id {
		t.Fatalf("charger generated transaction id %q not used (connector has %q)", id, c.Connectors()[0].TransactionID)
	}
	waitFor(t, "tx_stopped", 5*time.Second, func() bool { return c.HasEvent("tx_stopped", start) })
	for _, ev := range []string{"authorize_accepted", "tx_started", "status:Charging", "meter_values_ok", "status:Finishing"} {
		if !c.HasEvent(ev, start) {
			t.Errorf("missing event %s", ev)
		}
	}
	if c.HasEvent("call_error:*", start) {
		t.Errorf("CPMS rejected a message: %v", c.Events(start))
	}
	waitFor(t, "CPMS closed the transaction", 3*time.Second, func() bool { return len(openTransactions(t, srv.URL)) == 0 })
	if n := c.hub.Global().Snapshot().Actions["TransactionEvent"].OK; n < 3 {
		t.Fatalf("expected Started, Updated and Ended TransactionEvents, got %d", n)
	}
}

func TestAuthorizeRejected201(t *testing.T) {
	c, _ := newTestChargerWith(t, ProtocolOCPP201, nil)
	start := time.Now()
	c.StartSession(SessionOptions{IDTag: "INVALID-1"})
	waitFor(t, "authorize_rejected", 3*time.Second, func() bool { return c.HasEvent("authorize_rejected", start) })
	if c.HasEvent("tx_started", start) {
		t.Fatal("transaction started with an invalid token")
	}
}

func TestOfflineTransaction201(t *testing.T) {
	c, srv := newTestChargerWith(t, ProtocolOCPP201, nil)
	start := time.Now()
	c.Link().Set(netfault.Conditions{Down: true})
	waitFor(t, "offline", 3*time.Second, func() bool { return !c.Online() })
	c.StartSession(SessionOptions{Duration: 500 * time.Millisecond})
	waitFor(t, "offline session to end", 5*time.Second, func() bool { return c.HasEvent("tx_stopped", start) })
	if c.QueueLen() == 0 {
		t.Fatal("no queued TransactionEvents")
	}
	c.Link().Set(netfault.Conditions{})
	waitFor(t, "queue flush", 10*time.Second, func() bool { return c.QueueLen() == 0 && c.HasEvent("tx_confirmed", start) })
	if txs := openTransactions(t, srv.URL); len(txs) != 0 {
		t.Fatalf("CPMS still has open transactions: %v", txs)
	}
}

func TestRemoteCommands201(t *testing.T) {
	c, srv := newTestChargerWith(t, ProtocolOCPP201, nil)
	start := time.Now()
	post := func(cmd, body string) string {
		t.Helper()
		resp, err := http.Post(srv.URL+"/api/chargers/CP1/"+cmd, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: HTTP %d %v", cmd, resp.StatusCode, out)
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	if got := post("remote-start", `{"idTag":"R1"}`); !strings.Contains(got, "Accepted") {
		t.Fatalf("remote start: %s", got)
	}
	waitFor(t, "remote tx", 5*time.Second, c.Charging)
	if !c.HasEvent("received:RequestStartTransaction", start) || !c.HasEvent("command:remote_start", start) {
		t.Fatal("RequestStartTransaction not recorded")
	}
	if got := post("unlock", `{"connectorId":1}`); !strings.Contains(got, "OngoingAuthorizedTransaction") {
		t.Fatalf("unlock during a transaction: %s", got)
	}
	if got := post("charging-profile", `{"connectorId":1,"limitW":7000}`); !strings.Contains(got, "Accepted") {
		t.Fatalf("charging profile: %s", got)
	}
	if got := post("configuration", `{"key":"HeartbeatInterval","value":"120"}`); !strings.Contains(got, "Accepted") {
		t.Fatalf("SetVariables: %s", got)
	}
	tx := c.Connectors()[0].TransactionID
	if got := post("remote-stop", `{"transactionId":"`+tx+`"}`); !strings.Contains(got, "Accepted") {
		t.Fatalf("remote stop: %s", got)
	}
	waitFor(t, "tx stopped", 5*time.Second, func() bool { return !c.Charging() })
	waitFor(t, "CPMS closed the transaction", 3*time.Second, func() bool { return len(openTransactions(t, srv.URL)) == 0 })

	if err := c.InjectFault("ground_fault", 1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "faulted", 3*time.Second, func() bool { return c.HasStatus("Faulted") })
	c.ClearFault()

	post("reset", `{"type":"Hard"}`)
	waitFor(t, "reconnected after reset", 10*time.Second, func() bool { return c.HasEvent("reconnected", start) })
	if !c.HasEvent("command:reset", start) || c.HasEvent("call_error:*", start) {
		t.Fatalf("unexpected events: %v", c.Events(start))
	}
}
