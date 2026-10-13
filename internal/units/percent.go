// Package units holds small value types shared by test definitions and reports.
package units

import (
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Percent is a ratio stored as a fraction (0.25 == 25%).
//
// In YAML it is always written as a percentage: "25%", "0.1%" or a bare
// number such as 25 (also read as 25%).
type Percent float64

// ParsePercent parses "25%", "0.1%" or "25" into a fraction.
func ParsePercent(s string) (Percent, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, "%")
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, fmt.Errorf("invalid percentage %q", s)
	}
	if v < 0 || v > 100 {
		return 0, fmt.Errorf("percentage %v%% out of range 0-100", v)
	}
	return Percent(v / 100), nil
}

// UnmarshalYAML implements yaml.Unmarshaler.
func (p *Percent) UnmarshalYAML(node *yaml.Node) error {
	v, err := ParsePercent(node.Value)
	if err != nil {
		return fmt.Errorf("line %d: %w", node.Line, err)
	}
	*p = v
	return nil
}

// MarshalYAML implements yaml.Marshaler.
func (p Percent) MarshalYAML() (any, error) { return p.String(), nil }

// Fraction returns the value as a float in 0..1.
func (p Percent) Fraction() float64 { return float64(p) }

func (p Percent) String() string {
	return FormatPercent(float64(p))
}

// FormatPercent formats a fraction as a human readable percentage.
func FormatPercent(f float64) string {
	v := f * 100
	switch {
	case v == float64(int64(v)):
		return fmt.Sprintf("%d%%", int64(v))
	case v >= 10:
		return fmt.Sprintf("%.1f%%", v)
	default:
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".") + "%"
	}
}
