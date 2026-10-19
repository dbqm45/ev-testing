// Package scenario loads test definitions ("tests as code") and executes
// their scenarios against a virtual fleet.
package scenario

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/dbqm45/ev-testing/internal/charger"
	"github.com/dbqm45/ev-testing/internal/fleet"
	v16 "github.com/dbqm45/ev-testing/internal/ocpp/v16"
	"github.com/dbqm45/ev-testing/internal/units"
)

// Definition is a complete test definition, usually one YAML file kept in
// the CPMS repository and executed by CI.
type Definition struct {
	Name        string            `yaml:"name"`
	Description string            `yaml:"description"`
	Labels      map[string]string `yaml:"labels"`
	Target      Target            `yaml:"target"`
	Fleet       fleet.Spec        `yaml:"fleet"`
	Settings    Settings          `yaml:"settings"`
	Thresholds  Thresholds        `yaml:"thresholds"`
	// Suites includes every library scenario tagged with the suite name.
	Suites []string `yaml:"suites"`
	// Scenarios (alias: tests) run in order after the suites.
	Scenarios []ScenarioRef `yaml:"scenarios"`
	Tests     []ScenarioRef `yaml:"tests"`
	// Matrix is used by `evtest matrix` to run the definition against
	// several targets and charger models.
	Matrix *Matrix `yaml:"matrix"`
}

// Target is the CPMS under test.
type Target struct {
	URL string `yaml:"url"`
	// Protocol is ocpp1.6 (default), ocpp2.0.1 or auto (offer both, the CPMS
	// picks). fleet.models[].protocol overrides it for a mixed fleet.
	Protocol string `yaml:"protocol"`
	// Security is the OCPP Security Profile (Basic auth, TLS, client
	// certificates) used by every charger.
	Security fleet.SecuritySpec `yaml:"security"`
	Version  string             `yaml:"version"`
	Headers  map[string]string  `yaml:"headers"`
	// Commands are HTTP calls into the CPMS API used to trigger Central
	// System initiated operations (remote start, reset, ...). URL, body and
	// headers are Go templates with .ChargerID, .IDTag, .ConnectorID,
	// .TransactionID and any action vars.
	Commands map[string]HTTPCommand `yaml:"commands"`
	// Provision runs before the fleet connects, e.g. to register RFID tags
	// or charge points in the CPMS. Same template variables as commands.
	Provision []ProvisionStep `yaml:"provision"`
}

// ProvisionStep is an HTTP request sent once, or once per charger.
type ProvisionStep struct {
	Name        string `yaml:"name"`
	ForEach     string `yaml:"for_each"` // "charger" or "" (once)
	Concurrency int    `yaml:"concurrency"`
	HTTPCommand `yaml:",inline"`
}

// HTTPCommand is a templated HTTP request.
type HTTPCommand struct {
	Method  string            `yaml:"method"`
	URL     string            `yaml:"url"`
	Body    string            `yaml:"body"`
	Headers map[string]string `yaml:"headers"`
	// BasicAuth is "user:password" for HTTP Basic authentication.
	BasicAuth    string `yaml:"basic_auth"`
	ExpectStatus []int  `yaml:"expect_status"`
	// FailIf marks the request as failed when the response body contains
	// any of these strings. Many CPMS APIs answer HTTP 200 and report the
	// charger's rejection in the body.
	FailIf  []string      `yaml:"fail_if"`
	Timeout time.Duration `yaml:"timeout"`
}

// Settings tune the engine.
type Settings struct {
	// StartupTimeout bounds the initial fleet bootstrap.
	StartupTimeout time.Duration `yaml:"startup_timeout"`
	// StartupOnline is the share of chargers that must be online after
	// bootstrap (default 100%).
	StartupOnline *units.Percent `yaml:"startup_online"`
	// Settle is added after the last action when a scenario has no
	// explicit duration.
	Settle time.Duration `yaml:"settle"`
	// Isolation resets network conditions, faults and sessions after each
	// scenario and waits for the fleet to recover (default true).
	Isolation *bool `yaml:"isolation"`
	// RecoveryTimeout bounds the post-scenario recovery wait.
	RecoveryTimeout time.Duration `yaml:"recovery_timeout"`
	// Seed makes charger selection reproducible.
	Seed uint64 `yaml:"seed"`
}

// Matrix runs the same definition for every target × model combination.
type Matrix struct {
	Targets []MatrixTarget    `yaml:"targets"`
	Models  []fleet.ModelSpec `yaml:"models"`
}

// MatrixTarget is one CPMS version.
type MatrixTarget struct {
	Name    string `yaml:"name"`
	URL     string `yaml:"url"`
	Version string `yaml:"version"`
}

// Thresholds turn metrics into pass/fail checks. Scenario thresholds
// override the definition-wide ones field by field.
type Thresholds struct {
	MaxErrorRate          *units.Percent             `yaml:"max_error_rate"`
	MaxLatencyP95         *time.Duration             `yaml:"max_latency_p95"`
	MaxLatencyP99         *time.Duration             `yaml:"max_latency_p99"`
	MaxReconnectTime      *time.Duration             `yaml:"max_reconnect_time"`
	MaxSessionStartP95    *time.Duration             `yaml:"max_session_start_p95"`
	MinSessionSuccessRate *units.Percent             `yaml:"min_session_success_rate"`
	MaxTimeouts           *int                       `yaml:"max_timeouts"`
	Actions               map[string]ActionThreshold `yaml:"actions"`
}

// ActionThreshold applies to one OCPP action, e.g. StartTransaction.
type ActionThreshold struct {
	MaxLatencyP95 *time.Duration `yaml:"max_latency_p95"`
	MaxErrorRate  *units.Percent `yaml:"max_error_rate"`
}

// Merge returns t overridden by o.
func (t Thresholds) Merge(o *Thresholds) Thresholds {
	if o == nil {
		return t
	}
	out := t
	if o.MaxErrorRate != nil {
		out.MaxErrorRate = o.MaxErrorRate
	}
	if o.MaxLatencyP95 != nil {
		out.MaxLatencyP95 = o.MaxLatencyP95
	}
	if o.MaxLatencyP99 != nil {
		out.MaxLatencyP99 = o.MaxLatencyP99
	}
	if o.MaxReconnectTime != nil {
		out.MaxReconnectTime = o.MaxReconnectTime
	}
	if o.MaxSessionStartP95 != nil {
		out.MaxSessionStartP95 = o.MaxSessionStartP95
	}
	if o.MinSessionSuccessRate != nil {
		out.MinSessionSuccessRate = o.MinSessionSuccessRate
	}
	if o.MaxTimeouts != nil {
		out.MaxTimeouts = o.MaxTimeouts
	}
	if len(o.Actions) > 0 {
		out.Actions = map[string]ActionThreshold{}
		for k, v := range t.Actions {
			out.Actions[k] = v
		}
		for k, v := range o.Actions {
			out.Actions[k] = v
		}
	}
	return out
}

// Scenario is a timeline of actions with optional thresholds.
type Scenario struct {
	Name        string        `yaml:"name"`
	ID          string        `yaml:"id"`
	Category    string        `yaml:"category"`
	Description string        `yaml:"description"`
	Tags        []string      `yaml:"tags"`
	Duration    time.Duration `yaml:"duration"`
	Isolation   *bool         `yaml:"isolation"`
	Thresholds  *Thresholds   `yaml:"thresholds"`
	// Requires lists target.commands the scenario needs; without them the
	// scenario is skipped.
	Requires []string `yaml:"requires"`
	// SecurityProfiles limits the scenario to targets using one of these
	// security profiles (e.g. [1, 2] for Basic auth scenarios).
	SecurityProfiles []int `yaml:"security_profiles"`
	// Protocols limits the scenario to OCPP versions (e.g. ocpp2.0.1); it is
	// skipped when no charger of the fleet negotiated one of them.
	Protocols []string `yaml:"protocols"`
	Actions   []Action `yaml:"actions"`
}

// ScenarioRef references a library scenario (use + params) and/or defines
// one inline. Inline fields override the library scenario.
type ScenarioRef struct {
	Use      string         `yaml:"use"`
	Scenario string         `yaml:"scenario"` // alias of use
	Params   map[string]any `yaml:"params"`
	Inline   Scenario       `yaml:",inline"`
}

// Action is one step of a scenario timeline.
type Action struct {
	At     time.Duration `yaml:"at"`
	Action string        `yaml:"action"`
	Name   string        `yaml:"name"`

	fleet.Selector `yaml:",inline"`
	// SaveAs stores the selected chargers as a named group for later actions.
	SaveAs string `yaml:"save_as"`
	// Spread distributes the action over the selected chargers in this window.
	Spread time.Duration `yaml:"spread"`
	// Duration: for network/fault actions the effect is reverted afterwards;
	// for charging_start it is the session length.
	Duration time.Duration `yaml:"duration"`
	Interval time.Duration `yaml:"interval"`
	Mode     string        `yaml:"mode"`

	Latency       time.Duration `yaml:"latency"`
	Jitter        time.Duration `yaml:"jitter"`
	Loss          units.Percent `yaml:"loss"`
	BandwidthKbps int           `yaml:"bandwidth_kbps"`

	IDTag     string  `yaml:"id_tag"`
	Connector int     `yaml:"connector"`
	StartSoC  float64 `yaml:"start_soc"`

	Fault    string `yaml:"fault"`
	Password string `yaml:"password"` // set_password
	Kind     string `yaml:"kind"`
	Message  string `yaml:"message"`

	Command     string            `yaml:"command"`
	Vars        map[string]string `yaml:"vars"`
	HTTP        *HTTPCommand      `yaml:"http"`
	Run         string            `yaml:"run"`
	Concurrency int               `yaml:"concurrency"`

	Expect   *Expectation  `yaml:"expect"`
	Within   time.Duration `yaml:"within"`
	Severity string        `yaml:"severity"` // error (default) | warn
}

// Expectation is an assertion evaluated against the selected chargers.
type Expectation struct {
	Online   *units.Percent `yaml:"online"`
	Offline  *units.Percent `yaml:"offline"`
	Status   string         `yaml:"status"`
	Event    string         `yaml:"event"`
	NoEvent  string         `yaml:"no_event"`
	Ratio    *units.Percent `yaml:"ratio"`
	Since    string         `yaml:"since"` // scenario (default) | action
	MaxQueue *int           `yaml:"max_queue"`
}

var networkActions = map[string]bool{
	"disconnect": true, "reconnect": true, "latency": true, "packet_loss": true, "bandwidth": true,
	"blackhole": true, "dns_failure": true, "tls_failure": true, "tcp_reset": true, "flap": true,
	"clear_network": true,
}

var chargerActions = map[string]bool{
	"charging_start": true, "charging_stop": true, "ev_suspend": true, "ev_resume": true, "fault": true,
	"clear_fault": true, "reboot": true, "send": true, "probe": true, "select": true,
	"set_password": true, "firmware_fault": true, "clear_firmware_fault": true,
}

var otherActions = map[string]bool{"cpms_command": true, "http": true, "exec": true, "expect": true, "log": true}

// ActionNames lists supported actions.
func ActionNames() []string {
	var out []string
	for _, m := range []map[string]bool{networkActions, chargerActions, otherActions} {
		for k := range m {
			out = append(out, k)
		}
	}
	return out
}

// Load reads and validates a definition file.
func Load(path string) (*Definition, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse decodes and validates a definition. Unknown fields are rejected so
// typos do not silently disable checks.
func Parse(data []byte) (*Definition, error) {
	var d Definition
	dec := yaml.NewDecoder(bytes.NewReader([]byte(ExpandEnv(string(data)))))
	dec.KnownFields(true)
	if err := dec.Decode(&d); err != nil {
		return nil, err
	}
	d.applyDefaults()
	if err := d.Validate(); err != nil {
		return nil, err
	}
	return &d, nil
}

var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::-([^}]*))?\}`)

// ExpandEnv replaces ${VAR} and ${VAR:-default} so CI can inject URLs,
// versions and tokens. Bare $VAR is left alone for shell commands in exec.
func ExpandEnv(s string) string {
	return envRef.ReplaceAllStringFunc(s, func(m string) string {
		sub := envRef.FindStringSubmatch(m)
		if v, ok := os.LookupEnv(sub[1]); ok && v != "" {
			return v
		}
		return sub[2]
	})
}

func (d *Definition) applyDefaults() {
	if d.Name == "" {
		d.Name = "evtest run"
	}
	if d.Target.Protocol == "" {
		d.Target.Protocol = v16.Protocol
	}
	if d.Settings.StartupTimeout <= 0 {
		d.Settings.StartupTimeout = 60 * time.Second
	}
	if d.Settings.Settle <= 0 {
		d.Settings.Settle = 3 * time.Second
	}
	if d.Settings.RecoveryTimeout <= 0 {
		d.Settings.RecoveryTimeout = 90 * time.Second
	}
	if d.Settings.StartupOnline == nil {
		p := units.Percent(1)
		d.Settings.StartupOnline = &p
	}
	if d.Settings.Isolation == nil {
		t := true
		d.Settings.Isolation = &t
	}
	if d.Settings.Seed == 0 {
		d.Settings.Seed = uint64(time.Now().UnixNano())
	}
	if d.Fleet.Chargers == 0 {
		d.Fleet.Chargers = 10
	}
	d.Scenarios = append(d.Scenarios, d.Tests...)
	d.Tests = nil
}

// Validate checks the definition and every referenced scenario.
func (d *Definition) Validate() error {
	if d.Target.URL == "" && d.Matrix == nil {
		return fmt.Errorf("target.url is required")
	}
	if err := d.Target.Security.Validate(d.Target.URL); err != nil {
		return err
	}
	if _, err := charger.Offer(d.Target.Protocol); err != nil {
		return fmt.Errorf("target.protocol: %w", err)
	}
	for i, m := range append(append([]fleet.ModelSpec{}, d.Fleet.Models...), d.matrixModels()...) {
		if _, err := charger.Offer(m.Overrides.Protocol); err != nil {
			return fmt.Errorf("model %d (%s): %w", i, m.Profile, err)
		}
	}
	if _, err := charger.Offer(d.Fleet.Defaults.Protocol); err != nil {
		return fmt.Errorf("fleet.defaults.protocol: %w", err)
	}
	for i, p := range d.Target.Provision {
		if p.URL == "" {
			return fmt.Errorf("target.provision[%d]: url is required", i)
		}
		if p.ForEach != "" && p.ForEach != "charger" {
			return fmt.Errorf("target.provision[%d]: for_each must be \"charger\" or omitted", i)
		}
	}
	if _, err := d.Resolve(); err != nil {
		return err
	}
	return nil
}

// Resolve expands suites and library references into concrete scenarios.
func (d *Definition) Resolve() ([]Scenario, error) {
	var out []Scenario
	lib := Library()
	for _, suite := range d.Suites {
		entries := lib.Suite(suite)
		if len(entries) == 0 {
			return nil, fmt.Errorf("unknown suite %q (available: %s)", suite, strings.Join(lib.Suites(), ", "))
		}
		for _, e := range entries {
			sc, err := e.Render(nil)
			if err != nil {
				return nil, err
			}
			out = append(out, sc)
		}
	}
	for i, ref := range d.Scenarios {
		sc, err := ref.resolve(lib)
		if err != nil {
			return nil, fmt.Errorf("scenarios[%d]: %w", i, err)
		}
		out = append(out, sc)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no scenarios: add suites or scenarios")
	}
	for _, sc := range out {
		if err := sc.validate(); err != nil {
			return nil, fmt.Errorf("scenario %q: %w", sc.Name, err)
		}
	}
	return out, nil
}

func (r ScenarioRef) resolve(lib *Lib) (Scenario, error) {
	use := r.Use
	if use == "" {
		use = r.Scenario
	}
	if use == "" {
		if len(r.Params) > 0 {
			return Scenario{}, fmt.Errorf("params given without use")
		}
		return r.Inline, nil
	}
	e := lib.Get(use)
	if e == nil {
		return Scenario{}, fmt.Errorf("unknown library scenario %q (run `evtest scenarios`)", use)
	}
	sc, err := e.Render(r.Params)
	if err != nil {
		return Scenario{}, err
	}
	in := r.Inline
	if in.Name != "" {
		sc.Name = in.Name
	}
	if in.ID != "" {
		sc.ID = in.ID
	}
	if in.Category != "" {
		sc.Category = in.Category
	}
	if in.Description != "" {
		sc.Description = in.Description
	}
	if in.Duration > 0 {
		sc.Duration = in.Duration
	}
	if in.Isolation != nil {
		sc.Isolation = in.Isolation
	}
	if in.Thresholds != nil {
		merged := Thresholds{}
		if sc.Thresholds != nil {
			merged = *sc.Thresholds
		}
		merged = merged.Merge(in.Thresholds)
		sc.Thresholds = &merged
	}
	if len(in.Actions) > 0 {
		sc.Actions = append(sc.Actions, in.Actions...)
	}
	return sc, nil
}

func (sc Scenario) validate() error {
	if sc.Name == "" {
		return fmt.Errorf("name is required")
	}
	if len(sc.Actions) == 0 {
		return fmt.Errorf("no actions")
	}
	for _, p := range sc.Protocols {
		if p != charger.ProtocolOCPP16 && p != charger.ProtocolOCPP201 {
			return fmt.Errorf("protocols: %q is not %s or %s", p, charger.ProtocolOCPP16, charger.ProtocolOCPP201)
		}
	}
	groups := map[string]bool{}
	for i, a := range sc.Actions {
		where := fmt.Sprintf("actions[%d] (%s)", i, a.Action)
		if !networkActions[a.Action] && !chargerActions[a.Action] && !otherActions[a.Action] {
			return fmt.Errorf("%s: unknown action %q", where, a.Action)
		}
		if a.Group != "" && !groups[a.Group] {
			return fmt.Errorf("%s: group %q is used before it is defined with save_as", where, a.Group)
		}
		if a.SaveAs != "" {
			groups[a.SaveAs] = true
		}
		if a.Protocol != "" && a.Protocol != charger.ProtocolOCPP16 && a.Protocol != charger.ProtocolOCPP201 {
			return fmt.Errorf("%s: protocol selector must be %s or %s", where, charger.ProtocolOCPP16, charger.ProtocolOCPP201)
		}
		switch a.Action {
		case "fault":
			if _, ok := faultCodes()[a.Fault]; !ok {
				return fmt.Errorf("%s: unknown fault %q (one of %s)", where, a.Fault, strings.Join(charger.FaultKinds(), ", "))
			}
		case "firmware_fault":
			if !slices.Contains(charger.FirmwareFaultKinds(), a.Fault) {
				return fmt.Errorf("%s: unknown firmware fault %q (one of %s)", where, a.Fault, strings.Join(charger.FirmwareFaultKinds(), ", "))
			}
		case "set_password":
			if a.Password == "" {
				return fmt.Errorf("%s: set_password needs password", where)
			}
		case "flap":
			if a.Duration <= 0 {
				return fmt.Errorf("%s: flap needs a duration", where)
			}
		case "packet_loss":
			if a.Loss <= 0 {
				return fmt.Errorf("%s: packet_loss needs loss (e.g. loss: 20%%)", where)
			}
		case "latency":
			if a.Latency <= 0 {
				return fmt.Errorf("%s: latency needs latency (e.g. latency: 500ms)", where)
			}
		case "bandwidth":
			if a.BandwidthKbps <= 0 {
				return fmt.Errorf("%s: bandwidth needs bandwidth_kbps", where)
			}
		case "cpms_command":
			if a.Command == "" {
				return fmt.Errorf("%s: cpms_command needs command", where)
			}
		case "http":
			if a.HTTP == nil || a.HTTP.URL == "" {
				return fmt.Errorf("%s: http needs http.url", where)
			}
		case "send":
			switch a.Message {
			case "Heartbeat", "StatusNotification", "BootNotification", "DataTransfer":
			default:
				return fmt.Errorf("%s: send supports Heartbeat, StatusNotification, BootNotification, DataTransfer", where)
			}
		case "probe":
			switch a.Kind {
			case "unknown_action", "invalid_payload", "missing_fields", "invalid_json":
			default:
				return fmt.Errorf("%s: probe kind must be unknown_action, invalid_payload, missing_fields or invalid_json", where)
			}
		case "expect":
			e := a.Expect
			if e == nil {
				return fmt.Errorf("%s: expect block missing", where)
			}
			n := 0
			for _, set := range []bool{e.Online != nil, e.Offline != nil, e.Status != "", e.Event != "", e.NoEvent != "", e.MaxQueue != nil} {
				if set {
					n++
				}
			}
			if n != 1 {
				return fmt.Errorf("%s: expect needs exactly one of online, offline, status, event, no_event, max_queue", where)
			}
		}
	}
	return nil
}

func faultCodes() map[string]bool {
	m := map[string]bool{}
	for _, k := range charger.FaultKinds() {
		m[k] = true
	}
	return m
}

func (d *Definition) matrixModels() []fleet.ModelSpec {
	if d.Matrix == nil {
		return nil
	}
	return d.Matrix.Models
}
