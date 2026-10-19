// Package fleet creates and controls a population of virtual chargers.
package fleet

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dbqm45/ev-testing/internal/charger"
	"github.com/dbqm45/ev-testing/internal/metrics"
	"github.com/dbqm45/ev-testing/internal/units"
)

// ModelSpec selects a charger profile and its share of the fleet. Profile
// fields given inline override the built-in profile.
type ModelSpec struct {
	Profile   string          `yaml:"profile"`
	Weight    int             `yaml:"weight"`
	Overrides charger.Profile `yaml:",inline"`
}

// Spec describes the fleet.
type Spec struct {
	Chargers int           `yaml:"chargers"`
	IDPrefix string        `yaml:"id_prefix"`
	IDTags   []string      `yaml:"id_tags"`
	Models   []ModelSpec   `yaml:"models"`
	RampUp   time.Duration `yaml:"ramp_up"`
	// Defaults apply to every model before model specific overrides.
	Defaults charger.Profile `yaml:"defaults"`
}

// Target is the CPMS endpoint.
type Target struct {
	URL      string
	Protocol string // default for models without their own protocol
	Headers  map[string]string
	Security SecuritySpec
}

// Selector picks a subset of the fleet.
type Selector struct {
	Percentage units.Percent `yaml:"percentage"`
	Count      int           `yaml:"count"`
	Chargers   []string      `yaml:"chargers"`
	Model      string        `yaml:"model"`
	Protocol   string        `yaml:"protocol"` // negotiated OCPP version, e.g. ocpp2.0.1
	Where      string        `yaml:"where"`    // online | offline | charging | idle | faulted
	Group      string        `yaml:"group"`    // chargers saved by an earlier action's save_as
}

// IsZero reports whether the selector selects the whole fleet.
func (s Selector) IsZero() bool {
	return s.Percentage == 0 && s.Count == 0 && len(s.Chargers) == 0 && s.Model == "" && s.Protocol == "" && s.Where == "" && s.Group == ""
}

func (s Selector) String() string {
	var parts []string
	switch {
	case s.Count > 0:
		parts = append(parts, fmt.Sprintf("%d chargers", s.Count))
	case s.Percentage > 0:
		parts = append(parts, s.Percentage.String()+" of chargers")
	case len(s.Chargers) > 0:
		parts = append(parts, strings.Join(s.Chargers, ","))
	default:
		parts = append(parts, "all chargers")
	}
	if s.Group != "" {
		parts = append(parts, "in group "+s.Group)
	}
	if s.Model != "" {
		parts = append(parts, "model "+s.Model)
	}
	if s.Protocol != "" {
		parts = append(parts, "speaking "+s.Protocol)
	}
	if s.Where != "" {
		parts = append(parts, "where "+s.Where)
	}
	return strings.Join(parts, " ")
}

// Fleet is a set of running virtual chargers.
type Fleet struct {
	Chargers []*charger.Charger
	byID     map[string]*charger.Charger
	spec     Spec

	mu     sync.Mutex
	rng    *rand.Rand
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// New builds the fleet without connecting it.
func New(spec Spec, target Target, hub *metrics.Hub, runID string, seed uint64, tracer charger.Tracer) (*Fleet, error) {
	if spec.Chargers <= 0 {
		return nil, fmt.Errorf("fleet.chargers must be positive")
	}
	if spec.IDPrefix == "" {
		spec.IDPrefix = "EVT-"
	}
	if len(spec.Models) == 0 {
		spec.Models = []ModelSpec{{Profile: "generic-ac-22", Weight: 1}}
	}
	builtin := charger.Builtin()
	type resolved struct {
		profile charger.Profile
		weight  int
	}
	var models []resolved
	total := 0
	for _, m := range spec.Models {
		name := m.Profile
		if name == "" {
			name = m.Overrides.Name
		}
		base, ok := builtin[name]
		if !ok && m.Profile != "" {
			return nil, fmt.Errorf("unknown charger profile %q (built-in: %s)", m.Profile, strings.Join(charger.BuiltinNames(), ", "))
		}
		if base.Name == "" {
			base.Name = name
		}
		p := base.Merge(spec.Defaults).Merge(m.Overrides).WithDefaults()
		if err := p.Validate(); err != nil {
			return nil, err
		}
		w := m.Weight
		if w <= 0 {
			w = 1
		}
		total += w
		models = append(models, resolved{p, w})
	}

	if err := target.Security.Validate(target.URL); err != nil {
		return nil, err
	}
	sec, err := newSecurityBuilder(target.Security)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	for k, v := range target.Headers {
		header.Set(k, v)
	}
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	f := &Fleet{byID: map[string]*charger.Charger{}, spec: spec, rng: rng}
	for i := 0; i < spec.Chargers; i++ {
		id := fmt.Sprintf("%s%05d", spec.IDPrefix, i+1)
		// Deterministic weighted assignment.
		pick, acc := rng.IntN(total), 0
		var profile charger.Profile
		for _, m := range models {
			acc += m.weight
			if pick < acc {
				profile = m.profile
				break
			}
		}
		tag := fmt.Sprintf("EVTEST-%05d", i+1)
		if len(spec.IDTags) > 0 {
			tag = spec.IDTags[i%len(spec.IDTags)]
		}
		url := strings.TrimRight(target.URL, "/") + "/" + id
		if strings.Contains(target.URL, "{id}") {
			url = strings.ReplaceAll(target.URL, "{id}", id)
		}
		protocol := target.Protocol
		if profile.Protocol != "" {
			protocol = profile.Protocol
		}
		security, err := sec.build(id)
		if err != nil {
			return nil, err
		}
		c := charger.New(charger.Options{Security: security,
			ID: id, URL: url, Protocol: protocol, Header: header, Profile: profile,
			IDTag: tag, RunID: runID, Hub: hub, Tracer: tracer,
		})
		f.Chargers = append(f.Chargers, c)
		f.byID[id] = c
	}
	return f, nil
}

// Start connects all chargers, spreading the connects over the ramp-up
// period. It returns immediately.
func (f *Fleet) Start(ctx context.Context) {
	ctx, f.cancel = context.WithCancel(ctx)
	n := len(f.Chargers)
	for i, c := range f.Chargers {
		delay := time.Duration(0)
		if f.spec.RampUp > 0 && n > 1 {
			delay = f.spec.RampUp * time.Duration(i) / time.Duration(n-1)
		}
		f.wg.Add(1)
		go func(c *charger.Charger, delay time.Duration) {
			defer f.wg.Done()
			if delay > 0 {
				select {
				case <-time.After(delay):
				case <-ctx.Done():
					return
				}
			}
			c.Run(ctx)
		}(c, delay)
	}
}

// Stop disconnects every charger and waits for them to exit.
func (f *Fleet) Stop() {
	if f.cancel != nil {
		f.cancel()
	}
	for _, c := range f.Chargers {
		c.Link().Close()
	}
	f.wg.Wait()
}

// Get returns a charger by id.
func (f *Fleet) Get(id string) *charger.Charger { return f.byID[id] }

// Size returns the number of chargers.
func (f *Fleet) Size() int { return len(f.Chargers) }

// Matches reports whether c satisfies a "where" filter.
func Matches(c *charger.Charger, where string) bool {
	switch where {
	case "", "any", "all":
		return true
	case "online":
		return c.Online()
	case "offline":
		return !c.Online()
	case "charging":
		return c.Charging()
	case "idle":
		return c.Online() && !c.Busy() && !c.Faulted()
	case "faulted":
		return c.Faulted()
	}
	return false
}

// Select returns the chargers matching s. groups resolves Selector.Group.
func (f *Fleet) Select(s Selector, groups map[string][]*charger.Charger) ([]*charger.Charger, error) {
	pool := f.Chargers
	if s.Group != "" {
		g, ok := groups[s.Group]
		if !ok {
			return nil, fmt.Errorf("unknown group %q (define it with save_as on an earlier action)", s.Group)
		}
		pool = g
	}
	var candidates []*charger.Charger
	ids := map[string]bool{}
	for _, id := range s.Chargers {
		if f.byID[id] == nil {
			return nil, fmt.Errorf("unknown charger %q", id)
		}
		ids[id] = true
	}
	switch s.Where {
	case "", "any", "all", "online", "offline", "charging", "idle", "faulted":
	default:
		return nil, fmt.Errorf("unknown where filter %q", s.Where)
	}
	for _, c := range pool {
		if len(ids) > 0 && !ids[c.ID()] {
			continue
		}
		if s.Model != "" && c.Profile().Name != s.Model && c.Profile().Model != s.Model {
			continue
		}
		if s.Protocol != "" && c.Protocol() != s.Protocol {
			continue
		}
		if !Matches(c, s.Where) {
			continue
		}
		candidates = append(candidates, c)
	}
	n := len(candidates)
	switch {
	case s.Count > 0:
		n = min(s.Count, n)
	case s.Percentage > 0:
		n = int(math.Round(s.Percentage.Fraction() * float64(len(candidates))))
		if n == 0 && len(candidates) > 0 {
			n = 1
		}
	}
	if n == len(candidates) {
		return candidates, nil
	}
	f.mu.Lock()
	perm := f.rng.Perm(len(candidates))
	f.mu.Unlock()
	out := make([]*charger.Charger, n)
	for i := 0; i < n; i++ {
		out[i] = candidates[perm[i]]
	}
	return out, nil
}

// OnlineRatio returns the share of online chargers in list (whole fleet if nil).
func (f *Fleet) OnlineRatio(list []*charger.Charger) float64 {
	if list == nil {
		list = f.Chargers
	}
	if len(list) == 0 {
		return 1
	}
	n := 0
	for _, c := range list {
		if c.Online() {
			n++
		}
	}
	return float64(n) / float64(len(list))
}

// WaitOnline waits until at least ratio of the fleet is online.
func (f *Fleet) WaitOnline(ctx context.Context, ratio float64, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if f.OnlineRatio(nil) >= ratio {
			return true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Models counts chargers per profile name and configured protocol.
func (f *Fleet) Models() map[string]int {
	out := map[string]int{}
	for _, c := range f.Chargers {
		p := c.Profile()
		out[fmt.Sprintf("%s (%s %s fw %s, %s)", p.Name, p.Vendor, p.Model, p.Firmware, c.ProtocolSetting())]++
	}
	return out
}

// Protocols counts chargers per OCPP version negotiated on their current or
// last connection.
func (f *Fleet) Protocols() map[string]int {
	out := map[string]int{}
	for _, c := range f.Chargers {
		out[c.Protocol()]++
	}
	return out
}
