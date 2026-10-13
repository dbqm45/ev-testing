package ocpp

import "testing"

func TestRoundTrip(t *testing.T) {
	frame, err := Call("1", "Heartbeat", nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(frame) != `[2,"1","Heartbeat",{}]` {
		t.Fatalf("unexpected frame %s", frame)
	}
	m, err := Parse(frame)
	if err != nil || m.Type != TypeCall || m.Action != "Heartbeat" || m.ID != "1" {
		t.Fatalf("parse: %+v %v", m, err)
	}
	e, _ := Error("7", ErrNotImplemented, "nope")
	m, err = Parse(e)
	if err != nil || m.Type != TypeCallError || m.ErrorCode != ErrNotImplemented || m.ErrorDescription != "nope" {
		t.Fatalf("parse error: %+v %v", m, err)
	}
}

func TestParseMalformed(t *testing.T) {
	for _, in := range []string{`{`, `[]`, `[2,"x"]`, `[9,"x",{}]`} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: expected error", in)
		}
	}
	// The id survives so the receiver can answer with a CALLERROR.
	m, err := Parse([]byte(`[2,"abc","Heartbeat"]`))
	if err == nil || m == nil || m.ID != "abc" {
		t.Fatalf("expected partial message with id, got %+v %v", m, err)
	}
}
