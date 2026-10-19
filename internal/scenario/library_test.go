package scenario

import "testing"

// Every library scenario must render with its default parameters and pass
// validation, otherwise `evtest` would panic at startup.
func TestLibraryScenariosRender(t *testing.T) {
	lib := Library()
	if len(lib.All()) < 20 {
		t.Fatalf("expected at least 20 library scenarios, got %d", len(lib.All()))
	}
	ids := map[string]string{}
	for _, e := range lib.All() {
		sc, err := e.Render(nil)
		if err != nil {
			t.Errorf("%s: %v", e.Name, err)
			continue
		}
		if err := sc.validate(); err != nil {
			t.Errorf("%s: %v", e.Name, err)
		}
		if sc.Category == "" || sc.ID == "" || sc.Description == "" {
			t.Errorf("%s: id, category and description are required", e.Name)
		}
		if prev, dup := ids[sc.ID]; dup {
			t.Errorf("%s: duplicate id %s (also %s)", e.Name, sc.ID, prev)
		}
		ids[sc.ID] = e.Name
	}
}

func TestLibraryParams(t *testing.T) {
	e := Library().Get("network_loss")
	sc, err := e.Render(map[string]any{"percentage": "50%", "outage": "7s"})
	if err != nil {
		t.Fatal(err)
	}
	var disconnect *Action
	for i := range sc.Actions {
		if sc.Actions[i].Action == "disconnect" {
			disconnect = &sc.Actions[i]
		}
	}
	if disconnect == nil || disconnect.Percentage.Fraction() != 0.5 || disconnect.Duration.String() != "7s" {
		t.Fatalf("params not applied: %+v", disconnect)
	}
	if sc.Actions[2].At.String() != "10s" {
		t.Fatalf("add() not applied, got %s", sc.Actions[2].At)
	}
	if _, err := e.Render(map[string]any{"nope": 1}); err == nil {
		t.Fatal("unknown parameter accepted")
	}
}

func TestSuites(t *testing.T) {
	for _, s := range []string{"smoke", "mvp", "conformance-ocpp16", "conformance-ocpp201", "connectivity", "chaos", "hardware", "load"} {
		if len(Library().Suite(s)) == 0 {
			t.Errorf("suite %s is empty", s)
		}
	}
}

func TestParseRejectsTypos(t *testing.T) {
	_, err := Parse([]byte(`
target: {url: ws://localhost:9000/ocpp}
fleet: {chargers: 5}
scenarios:
  - name: x
    actions:
      - {at: 1s, action: disconnect, percentag: 10%}
`))
	if err == nil {
		t.Fatal("typo in field name was accepted")
	}
}

func TestParseThresholdsAndSuites(t *testing.T) {
	d, err := Parse([]byte(`
name: release
target: {url: ws://localhost:9000/ocpp}
fleet: {chargers: 5}
suites: [smoke]
thresholds:
  max_error_rate: 0.1%
  max_latency_p95: 500ms
tests:
  - use: network_loss
    params: {percentage: 10%}
    thresholds: {max_reconnect_time: 30s}
`))
	if err != nil {
		t.Fatal(err)
	}
	if d.Thresholds.MaxErrorRate.Fraction() != 0.001 {
		t.Fatalf("max_error_rate = %v", *d.Thresholds.MaxErrorRate)
	}
	scs, err := d.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	last := scs[len(scs)-1]
	if last.Name != "network_loss" || last.Thresholds == nil || last.Thresholds.MaxReconnectTime == nil {
		t.Fatalf("override not applied: %+v", last)
	}
}

func TestExpandEnv(t *testing.T) {
	t.Setenv("EVT_X", "set")
	got := ExpandEnv("a=${EVT_X} b=${EVT_MISSING:-dflt} c=${EVT_MISSING} d=$HOME")
	if got != "a=set b=dflt c= d=$HOME" {
		t.Fatalf("got %q", got)
	}
}
