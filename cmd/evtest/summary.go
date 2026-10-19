package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/dbqm45/ev-testing/internal/report"
	"github.com/dbqm45/ev-testing/internal/units"
)

// cmdSummary prints a Markdown summary of a run for pull request comments
// and CI job summaries, optionally compared with a baseline run.
func cmdSummary(args []string) int {
	fs := flag.NewFlagSet("summary", flag.ExitOnError)
	baseline := fs.String("baseline", "", "result.json of an earlier run (e.g. the last release) to compare with")
	tol := fs.String("tolerance", "20%", "allowed degradation before a metric counts as regression")
	reportURL := fs.String("report-url", "", "link to the full report (CI artifact or job page)")
	out := fs.String("o", "", "write the summary to this file instead of stdout (appended, e.g. $GITHUB_STEP_SUMMARY)")
	exitCode := fs.Bool("exit-code", false, "exit 1 when the run failed or regressed against the baseline")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fail(errors.New("usage: evtest summary [flags] result.json"))
	}
	res, err := report.Load(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	var cmp *report.Comparison
	if *baseline != "" {
		t, err := units.ParsePercent(*tol)
		if err != nil {
			return fail(err)
		}
		base, err := report.Load(*baseline)
		if err != nil {
			return fail(fmt.Errorf("baseline: %w", err))
		}
		cmp = report.Compare(base, res, report.CompareOptions{Tolerance: t.Fraction()})
	}
	w := os.Stdout
	if *out != "" {
		f, err := os.OpenFile(*out, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		w = f
	}
	report.WriteMarkdown(w, res, cmp, report.MarkdownOptions{ReportURL: *reportURL})
	if *exitCode && (res.Status == report.Fail || res.Status == report.Error || (cmp != nil && cmp.Regressions > 0)) {
		return exitFail
	}
	return exitPass
}
