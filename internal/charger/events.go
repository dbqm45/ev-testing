package charger

import (
	"path"
	"sync"
	"time"
)

// Event is one entry of a charger's timeline. Types are short, matchable
// identifiers such as "boot_accepted", "status:Charging",
// "received:RemoteStartTransaction" or "call_error:StartTransaction:InternalError".
type Event struct {
	At     time.Time `json:"at"`
	Type   string    `json:"type"`
	Detail string    `json:"detail,omitempty"`
}

const eventCapacity = 512

// EventLog is a bounded ring buffer of events.
type EventLog struct {
	mu     sync.Mutex
	events []Event
	next   int
	full   bool
}

func newEventLog() *EventLog { return &EventLog{events: make([]Event, eventCapacity)} }

func (l *EventLog) add(typ, detail string) {
	l.mu.Lock()
	l.events[l.next] = Event{At: time.Now(), Type: typ, Detail: detail}
	l.next = (l.next + 1) % len(l.events)
	if l.next == 0 {
		l.full = true
	}
	l.mu.Unlock()
}

// Since returns events recorded at or after t, oldest first.
func (l *EventLog) Since(t time.Time) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Event
	visit := func(e Event) {
		if !e.At.Before(t) && e.Type != "" {
			out = append(out, e)
		}
	}
	if l.full {
		for _, e := range l.events[l.next:] {
			visit(e)
		}
	}
	for _, e := range l.events[:l.next] {
		visit(e)
	}
	return out
}

// Has reports whether an event matching the glob pattern was recorded at or
// after t.
func (l *EventLog) Has(pattern string, t time.Time) bool {
	for _, e := range l.Since(t) {
		if MatchEvent(pattern, e.Type) {
			return true
		}
	}
	return false
}

// MatchEvent matches an event type against a glob pattern ("*" matches any
// run of characters, including ':').
func MatchEvent(pattern, typ string) bool {
	if pattern == typ {
		return true
	}
	ok, _ := path.Match(pattern, typ)
	if ok {
		return true
	}
	// path.Match does not let '*' cross '/', but event types use ':' so this
	// only matters for odd patterns; fall back to a simple prefix glob.
	if n := len(pattern); n > 0 && pattern[n-1] == '*' {
		prefix := pattern[:n-1]
		return len(typ) >= len(prefix) && typ[:len(prefix)] == prefix
	}
	return false
}
