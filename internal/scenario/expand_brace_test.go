package scenario

import "testing"

func TestExpandEnvDefaultWithBraces(t *testing.T) {
	t.Setenv("EVT_UNSET_X", "")
	got := ExpandEnv("url: ${EVT_UNSET_X:-wss://cpms/ocpp/{id}}")
	if got != "url: wss://cpms/ocpp/{id}" {
		t.Fatalf("got %q", got)
	}
}
