package scenario

import (
	"bytes"
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"
)

//go:embed library/*.yaml
var libraryFS embed.FS

// LibEntry is a parameterised library scenario. The YAML file is a Go
// template; templated values must be quoted so the file stays valid YAML.
type LibEntry struct {
	Name        string         `yaml:"name"`
	ID          string         `yaml:"id"`
	Category    string         `yaml:"category"`
	Description string         `yaml:"description"`
	Tags        []string       `yaml:"tags"`
	Params      map[string]any `yaml:"params"`
	raw         string
}

// Lib is the scenario library.
type Lib struct {
	entries map[string]*LibEntry
}

var (
	libOnce sync.Once
	lib     *Lib
	libErr  error
)

// Library returns the built-in scenario library. It panics if an embedded
// file is invalid, which the unit tests guard against.
func Library() *Lib {
	libOnce.Do(func() { lib, libErr = loadLibrary() })
	if libErr != nil {
		panic(libErr)
	}
	return lib
}

func loadLibrary() (*Lib, error) {
	files, err := libraryFS.ReadDir("library")
	if err != nil {
		return nil, err
	}
	l := &Lib{entries: map[string]*LibEntry{}}
	for _, f := range files {
		data, err := libraryFS.ReadFile(path.Join("library", f.Name()))
		if err != nil {
			return nil, err
		}
		var e LibEntry
		if err := yaml.Unmarshal(data, &e); err != nil {
			return nil, fmt.Errorf("library/%s: %w", f.Name(), err)
		}
		e.raw = string(data)
		if e.Name == "" {
			e.Name = strings.TrimSuffix(f.Name(), ".yaml")
		}
		l.entries[e.Name] = &e
	}
	return l, nil
}

// Get returns a library entry by name.
func (l *Lib) Get(name string) *LibEntry { return l.entries[name] }

// All returns entries sorted by category and name.
func (l *Lib) All() []*LibEntry {
	out := make([]*LibEntry, 0, len(l.entries))
	for _, e := range l.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Suite returns entries tagged with the suite name, ordered by ID then name.
func (l *Lib) Suite(name string) []*LibEntry {
	var out []*LibEntry
	for _, e := range l.All() {
		for _, t := range e.Tags {
			if t == name {
				out = append(out, e)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Suites lists all suite tags.
func (l *Lib) Suites() []string {
	set := map[string]bool{}
	for _, e := range l.entries {
		for _, t := range e.Tags {
			set[t] = true
		}
	}
	var out []string
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var templateFuncs = template.FuncMap{
	// add sums durations: {{add "5s" .outage}} -> "35s".
	"add": func(vals ...any) (string, error) {
		var total time.Duration
		for _, v := range vals {
			d, err := time.ParseDuration(fmt.Sprint(v))
			if err != nil {
				return "", err
			}
			total += d
		}
		return total.String(), nil
	},
}

// Render instantiates the scenario with params overriding the defaults.
func (e *LibEntry) Render(params map[string]any) (Scenario, error) {
	data := map[string]string{}
	for k, v := range e.Params {
		data[k] = fmt.Sprint(v)
	}
	for k, v := range params {
		if _, ok := e.Params[k]; !ok {
			var known []string
			for p := range e.Params {
				known = append(known, p)
			}
			sort.Strings(known)
			return Scenario{}, fmt.Errorf("scenario %q has no parameter %q (parameters: %s)", e.Name, k, strings.Join(known, ", "))
		}
		data[k] = fmt.Sprint(v)
	}
	tmpl, err := template.New(e.Name).Funcs(templateFuncs).Option("missingkey=error").Parse(e.raw)
	if err != nil {
		return Scenario{}, fmt.Errorf("library scenario %q: %w", e.Name, err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return Scenario{}, fmt.Errorf("library scenario %q: %w", e.Name, err)
	}
	var file struct {
		Scenario `yaml:",inline"`
		Params   map[string]any `yaml:"params"`
	}
	dec := yaml.NewDecoder(&buf)
	dec.KnownFields(true)
	if err := dec.Decode(&file); err != nil {
		return Scenario{}, fmt.Errorf("library scenario %q: %w", e.Name, err)
	}
	return file.Scenario, nil
}
