package report

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/dbqm45/ev-testing/internal/units"
)

// MarkdownMarker starts every Markdown summary; CI integrations use it to
// find and update their previous pull request comment instead of adding a
// new one per run.
const MarkdownMarker = "<!-- evtest-summary -->"

// MarkdownOptions tune the Markdown summary.
type MarkdownOptions struct {
	// ReportURL links the full report (e.g. the CI artifact or job page).
	ReportURL string
	// MaxFailures limits the listed failures (default 10).
	MaxFailures int
}

// cell makes text safe for a Markdown table cell.
func cell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	return truncate(s, 160)
}

// WriteMarkdown writes a compact summary for pull request comments and CI
// job summaries (GitHub, GitLab): status, key metrics, category scores,
// failures with a charger timeline, and the differential comparison with a
// baseline run when cmp is not nil.
func WriteMarkdown(w io.Writer, r *Result, cmp *Comparison, o MarkdownOptions) {
	if o.MaxFailures <= 0 {
		o.MaxFailures = 10
	}
	fmt.Fprintln(w, MarkdownMarker)
	title := r.Name
	if r.TargetVersion != "" {
		title += " · CPMS " + r.TargetVersion
	}
	verdict, mark := string(r.Status), icon(r.Status)
	if cmp != nil && cmp.Regressions > 0 {
		verdict += fmt.Sprintf(", %d regression(s) vs %s", cmp.Regressions, cmp.Baseline)
		mark = "🔴"
	}
	fmt.Fprintf(w, "## %s evtest: %s — %s\n\n", mark, verdict, title)

	protocols := r.Protocol
	if len(r.Protocols) > 0 {
		var parts []string
		for _, p := range slices.Sorted(maps.Keys(r.Protocols)) {
			parts = append(parts, fmt.Sprintf("%s × %d", p, r.Protocols[p]))
		}
		protocols = strings.Join(parts, ", ")
	}
	msgs := r.Metrics.Counters["messages_sent"] + r.Metrics.Counters["messages_received"]
	fmt.Fprintln(w, "| Chargers | OCPP | Duration | Messages | Latency p50 / p95 | Error rate |")
	fmt.Fprintln(w, "|---:|---|---:|---:|---:|---:|")
	fmt.Fprintf(w, "| %d | %s | %s | %s | %.0f / %.0f ms | %s |\n\n", r.Chargers, cell(protocols),
		(time.Duration(r.DurationSec * float64(time.Second))).Round(time.Second), humanCount(msgs),
		r.Metrics.Latency.P50Ms, r.Metrics.Latency.P95Ms, units.FormatPercent(r.Metrics.ErrorRate))

	if len(r.Categories) > 0 {
		var cats []string
		for _, c := range r.Categories {
			mark := "✅"
			if c.Passed < c.Total {
				mark = "❌"
			}
			cats = append(cats, fmt.Sprintf("%s %s %s (%d/%d)", mark, c.Name, units.FormatPercent(c.Score), c.Passed, c.Total))
		}
		fmt.Fprintf(w, "%s\n\n", strings.Join(cats, " · "))
	}

	fails := r.Failures()
	if len(fails) > 0 {
		fmt.Fprintf(w, "### Failures (%d)\n\n", len(fails))
		fmt.Fprintln(w, "| Scenario | Check | Actual | Expected |")
		fmt.Fprintln(w, "|---|---|---|---|")
		for i, f := range fails {
			if i == o.MaxFailures {
				fmt.Fprintf(w, "| … | %d more | | |\n", len(fails)-i)
				break
			}
			actual := f.Check.Actual
			if actual == "" {
				actual = f.Check.Message
			}
			fmt.Fprintf(w, "| %s | %s | %s | %s |\n", cell(f.Scenario.Name), cell(f.Check.Name), cell(actual), cell(f.Check.Expected))
		}
		fmt.Fprintln(w)
		shown := 0
		for _, f := range fails {
			if len(f.Check.Samples) == 0 || shown == 3 {
				continue
			}
			shown++
			s := f.Check.Samples[0]
			fmt.Fprintf(w, "<details><summary>Timeline of %s (%s) — %s / %s</summary>\n\n```\n", s.ChargerID, s.Model, f.Scenario.Name, f.Check.Name)
			for i, ev := range s.Timeline {
				if i == 40 {
					fmt.Fprintf(w, "… %d more events\n", len(s.Timeline)-i)
					break
				}
				fmt.Fprintf(w, "%7.2fs  %-34s %s\n", ev.OffsetSec, ev.Type, truncate(strings.ReplaceAll(ev.Detail, "```", "'''"), 80))
			}
			fmt.Fprint(w, "```\n\n</details>\n\n")
		}
	}

	if cmp != nil {
		writeComparisonMarkdown(w, cmp)
	}

	fmt.Fprintf(w, "<details><summary>Scenarios (%d)</summary>\n\n", len(r.Scenarios))
	fmt.Fprintln(w, "| | Scenario | Category | Duration | Status |")
	fmt.Fprintln(w, "|---|---|---|---:|---|")
	for _, s := range r.Scenarios {
		fmt.Fprintf(w, "| %s | %s | %s | %.1f s | %s |\n", icon(s.Status), cell(s.Name), cell(s.Category), s.DurationSec, s.Status)
	}
	fmt.Fprint(w, "\n</details>\n\n")

	footer := fmt.Sprintf("Run `%s`, target %s", r.RunID, r.Target)
	if o.ReportURL != "" {
		footer += fmt.Sprintf(" · [full report](%s)", o.ReportURL)
	}
	fmt.Fprintf(w, "<sub>%s</sub>\n", footer)
}

func writeComparisonMarkdown(w io.Writer, c *Comparison) {
	fmt.Fprintf(w, "### Compared with %s (tolerance %s)\n\n", c.Baseline, units.FormatPercent(c.Tolerance))
	var notable []Delta
	for _, d := range c.Deltas {
		if d.Regression || d.Improvement || d.Unit == "status" {
			notable = append(notable, d)
		}
	}
	if c.Regressions == 0 {
		fmt.Fprint(w, "✅ No regression.\n\n")
	} else {
		fmt.Fprintf(w, "🔴 **%d metric(s) degraded beyond tolerance.**\n\n", c.Regressions)
	}
	if len(notable) == 0 {
		return
	}
	fmt.Fprintln(w, "| | Scenario | Metric | Baseline | Candidate | Change |")
	fmt.Fprintln(w, "|---|---|---|---:|---:|---:|")
	for i, d := range notable {
		if i == 30 {
			fmt.Fprintf(w, "| | … %d more | | | | |\n", len(notable)-i)
			break
		}
		mark := ""
		switch {
		case d.Regression:
			mark = "🔴"
		case d.Improvement:
			mark = "🟢"
		}
		if d.Unit == "status" {
			fmt.Fprintf(w, "| %s | %s | %s | | | |\n", mark, cell(d.Scenario), cell(d.Metric))
			continue
		}
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s | %+.0f%% |\n", mark, cell(d.Scenario), cell(d.Metric),
			fmtVal(d.Baseline, d.Unit), fmtVal(d.Candidate, d.Unit), d.Change*100)
	}
	fmt.Fprintln(w)
}
