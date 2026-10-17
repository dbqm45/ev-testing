package scenario

import "testing"

func TestRewriteHost(t *testing.T) {
	const alias = "host.docker.internal"
	cases := map[string]string{
		"ws://localhost:9000/ocpp":            "ws://host.docker.internal:9000/ocpp",
		"ws://127.0.0.1:9000/ocpp/{id}":       "ws://host.docker.internal:9000/ocpp/{id}",
		"http://localhost/api":                "http://host.docker.internal/api",
		"http://[::1]:8080/x":                 "http://host.docker.internal:8080/x",
		"wss://cpms.example.com/ocpp":         "wss://cpms.example.com/ocpp",
		"http://localhost.example.com:80/api": "http://localhost.example.com:80/api",
		"ws://steve:8180/steve":               "ws://steve:8180/steve",
	}
	for in, want := range cases {
		if got := rewriteHost(in, alias); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestRewriteLocalhostDefinition(t *testing.T) {
	d, err := Parse([]byte(`
target:
  url: ws://localhost:9000/ocpp
  provision: [{url: "http://127.0.0.1:9000/api/tags"}]
  commands:
    reset: {url: "http://localhost:9000/api/{{.ChargerID}}/reset"}
    remote_start: {url: "https://cpms.example.com/start"}
fleet: {chargers: 1}
suites: [smoke]
`))
	if err != nil {
		t.Fatal(err)
	}
	if n := d.RewriteLocalhost("host.docker.internal"); n != 3 {
		t.Fatalf("rewrote %d URLs, want 3", n)
	}
	if d.Target.URL != "ws://host.docker.internal:9000/ocpp" ||
		d.Target.Provision[0].URL != "http://host.docker.internal:9000/api/tags" ||
		d.Target.Commands["reset"].URL != "http://host.docker.internal:9000/api/{{.ChargerID}}/reset" ||
		d.Target.Commands["remote_start"].URL != "https://cpms.example.com/start" {
		t.Fatalf("unexpected result: %+v", d.Target)
	}
}
