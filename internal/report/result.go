// Package report holds test results and renders them as console output,
// JSON, JUnit XML and a self-contained HTML dashboard.
package report

import (
	"encoding/json"
	"os"
	"sort"
	"time"

	"github.com/dbqm45/ev-testing/internal/metrics"
)

// Status of a run, scenario or check.
type Status string

const (
	Pass  Status = "PASS"
	Fail  Status = "FAIL"
	Warn  Status = "WARN"
	Error Status = "ERROR"
	Skip  Status = "SKIP"
)

// Result is the outcome of a test run.
type Result struct {
	Name          string            `json:"name"`
	RunID         string            `json:"run_id"`
	Target        string            `json:"target"`
	TargetVersion string            `json:"target_version,omitempty"`
	Protocol      string            `json:"protocol"`            // OCPP version(s) the fleet spoke, e.g. "ocpp1.6, ocpp2.0.1"
	Protocols     map[string]int    `json:"protocols,omitempty"` // chargers per negotiated version
	StartedAt     time.Time         `json:"started_at"`
	DurationSec   float64           `json:"duration_sec"`
	Status        Status            `json:"status"`
	Chargers      int               `json:"chargers"`
	Models        map[string]int    `json:"models"`
	Scenarios     []*ScenarioResult `json:"scenarios"`
	Categories    []CategoryScore   `json:"categories"`
	Metrics       metrics.Snapshot  `json:"metrics"`
	Labels        map[string]string `json:"labels,omitempty"`
}

// ScenarioResult is the outcome of one scenario.
type ScenarioResult struct {
	Name        string           `json:"name"`
	ID          string           `json:"id,omitempty"`
	Category    string           `json:"category,omitempty"`
	Description string           `json:"description,omitempty"`
	Status      Status           `json:"status"`
	StartedAt   time.Time        `json:"started_at"`
	DurationSec float64          `json:"duration_sec"`
	Checks      []Check          `json:"checks"`
	Metrics     metrics.Snapshot `json:"metrics"`
	Log         []LogEntry       `json:"log,omitempty"`
}

// LogEntry records an action executed by the scenario engine.
type LogEntry struct {
	OffsetSec float64 `json:"offset_sec"`
	Message   string  `json:"message"`
}

// Check is a single assertion.
type Check struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"` // threshold | expectation | action | recovery
	Status   Status   `json:"status"`
	Expected string   `json:"expected,omitempty"`
	Actual   string   `json:"actual,omitempty"`
	Message  string   `json:"message,omitempty"`
	Samples  []Sample `json:"samples,omitempty"`
}

// Sample is the timeline of one charger that violated a check.
type Sample struct {
	ChargerID string          `json:"charger_id"`
	Model     string          `json:"model"`
	State     string          `json:"state"`
	Timeline  []TimelineEvent `json:"timeline"`
}

// TimelineEvent is one event, relative to the scenario start.
type TimelineEvent struct {
	OffsetSec float64 `json:"offset_sec"`
	Type      string  `json:"type"`
	Detail    string  `json:"detail,omitempty"`
}

// CategoryScore summarises scenarios of one category (e.g. "Core",
// "Connectivity") as a pass percentage.
type CategoryScore struct {
	Name   string  `json:"name"`
	Passed int     `json:"passed"`
	Total  int     `json:"total"`
	Score  float64 `json:"score"`
}

// Finalize derives scenario and run statuses and category scores.
func (r *Result) Finalize() {
	r.Status = Pass
	cats := map[string]*CategoryScore{}
	var order []string
	for _, s := range r.Scenarios {
		s.Status = ScenarioStatus(s.Checks)
		switch {
		case s.Status == Fail || s.Status == Error:
			r.Status = Fail
		case s.Status == Warn && r.Status == Pass:
			r.Status = Warn
		}
		if s.Status == Skip {
			continue
		}
		cat := s.Category
		if cat == "" {
			cat = "General"
		}
		cs, ok := cats[cat]
		if !ok {
			cs = &CategoryScore{Name: cat}
			cats[cat] = cs
			order = append(order, cat)
		}
		cs.Total++
		if s.Status == Pass || s.Status == Warn {
			cs.Passed++
		}
	}
	r.Categories = nil
	for _, name := range order {
		cs := cats[name]
		cs.Score = float64(cs.Passed) / float64(cs.Total)
		r.Categories = append(r.Categories, *cs)
	}
	sort.SliceStable(r.Categories, func(i, j int) bool { return r.Categories[i].Name < r.Categories[j].Name })
}

// ScenarioStatus aggregates check statuses.
func ScenarioStatus(checks []Check) Status {
	if len(checks) == 1 && checks[0].Status == Skip {
		return Skip
	}
	st := Pass
	for _, c := range checks {
		switch c.Status {
		case Error:
			return Error
		case Fail:
			st = Fail
		case Warn:
			if st == Pass {
				st = Warn
			}
		}
	}
	return st
}

// Failures returns failed checks across scenarios.
func (r *Result) Failures() []struct {
	Scenario *ScenarioResult
	Check    Check
} {
	var out []struct {
		Scenario *ScenarioResult
		Check    Check
	}
	for _, s := range r.Scenarios {
		for _, c := range s.Checks {
			if c.Status == Fail || c.Status == Error {
				out = append(out, struct {
					Scenario *ScenarioResult
					Check    Check
				}{s, c})
			}
		}
	}
	return out
}

// WriteJSON stores the result.
func (r *Result) WriteJSON(path string) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// Load reads a result written by WriteJSON.
func Load(path string) (*Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}
