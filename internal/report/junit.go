package report

import (
	"encoding/xml"
	"fmt"
	"os"
	"strings"
)

type junitSuites struct {
	XMLName  xml.Name     `xml:"testsuites"`
	Name     string       `xml:"name,attr"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Time     float64      `xml:"time,attr"`
	Suites   []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Time     float64     `xml:"time,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	Name      string        `xml:"name,attr"`
	Classname string        `xml:"classname,attr"`
	Time      float64       `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
	Skipped   *struct{}     `xml:"skipped,omitempty"`
	SystemOut string        `xml:"system-out,omitempty"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

// WriteJUnit writes one test suite per scenario and one test case per check,
// which CI systems (GitHub Actions, GitLab, Jenkins) render natively.
func WriteJUnit(path string, r *Result) error {
	out := junitSuites{Name: r.Name, Time: r.DurationSec}
	for _, s := range r.Scenarios {
		suite := junitSuite{Name: s.Name, Time: s.DurationSec}
		for _, c := range s.Checks {
			tc := junitCase{Name: c.Name, Classname: strings.ReplaceAll(s.Category+"."+s.Name, " ", "_")}
			switch c.Status {
			case Fail, Error:
				var b strings.Builder
				fmt.Fprintf(&b, "expected: %s\nactual:   %s\n%s\n", c.Expected, c.Actual, c.Message)
				for _, smp := range c.Samples {
					fmt.Fprintf(&b, "\ncharger %s (%s, %s):\n", smp.ChargerID, smp.Model, smp.State)
					for _, ev := range smp.Timeline {
						fmt.Fprintf(&b, "  %7.2fs %-34s %s\n", ev.OffsetSec, ev.Type, ev.Detail)
					}
				}
				tc.Failure = &junitFailure{Message: c.Actual + " (expected " + c.Expected + ")", Text: b.String()}
				suite.Failures++
			case Skip:
				tc.Skipped = &struct{}{}
				suite.Skipped++
			default:
				tc.SystemOut = c.Actual
			}
			suite.Cases = append(suite.Cases, tc)
			suite.Tests++
		}
		out.Tests += suite.Tests
		out.Failures += suite.Failures
		out.Suites = append(out.Suites, suite)
	}
	data, err := xml.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), data...), 0o644)
}
