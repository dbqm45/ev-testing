package report

import (
	"html/template"
	"os"
	"sort"
	"time"

	"github.com/dbqm45/ev-testing/internal/metrics"
	"github.com/dbqm45/ev-testing/internal/units"
)

// WriteHTML renders a self-contained HTML report.
func WriteHTML(path string, r *Result) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	type actionRow struct {
		Name string
		metrics.ActionSnapshot
	}
	var rows []actionRow
	for k, v := range r.Metrics.Actions {
		rows = append(rows, actionRow{k, v})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return htmlTmpl.Execute(f, map[string]any{
		"R":        r,
		"Failures": r.Failures(),
		"Actions":  rows,
		"Messages": r.Metrics.Counters["messages_sent"] + r.Metrics.Counters["messages_received"],
		"Duration": (time.Duration(r.DurationSec * float64(time.Second))).Round(time.Second).String(),
	})
}

var htmlTmpl = template.Must(template.New("report").Funcs(template.FuncMap{
	"pct": units.FormatPercent,
	"lower": func(s Status) string {
		return map[Status]string{Pass: "pass", Fail: "fail", Error: "fail", Warn: "warn", Skip: "skip"}[s]
	},
	"human": humanCount,
	"width": func(f float64) string { return units.FormatPercent(f) },
}).Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.R.Name}} — evtest report</title>
<style>
:root{--bg:#f6f7f9;--card:#fff;--fg:#1c2330;--muted:#5d6878;--line:#e2e6ec;--pass:#13804b;--fail:#c62f2f;--warn:#a86400;--skip:#6b7280;--bar:#2563eb;--code:#f0f2f5}
@media (prefers-color-scheme:dark){:root{--bg:#0f1318;--card:#171c23;--fg:#e6e9ee;--muted:#98a2b3;--line:#2a313b;--pass:#3fb67a;--fail:#f06262;--warn:#e0a03a;--skip:#9aa3af;--bar:#5b8def;--code:#1f252e}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.5 system-ui,-apple-system,Segoe UI,Roboto,sans-serif}
main{max-width:1100px;margin:0 auto;padding:24px 16px 64px}
h1{font-size:22px;margin:0}h2{font-size:16px;margin:32px 0 12px}
.card{background:var(--card);border:1px solid var(--line);border-radius:10px;padding:16px}
.head{display:flex;justify-content:space-between;align-items:flex-start;gap:16px;flex-wrap:wrap}
.badge{font-weight:700;padding:4px 12px;border-radius:999px;color:#fff;font-size:13px;letter-spacing:.04em}
.badge.pass{background:var(--pass)}.badge.fail{background:var(--fail)}.badge.warn{background:var(--warn)}.badge.skip{background:var(--skip)}
.muted{color:var(--muted)}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:12px;margin-top:16px}
.stat b{display:block;font-size:22px;font-variant-numeric:tabular-nums}.stat span{color:var(--muted);font-size:12px;text-transform:uppercase;letter-spacing:.05em}
.cats{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:12px}
.cat b{font-size:24px;font-variant-numeric:tabular-nums}.meter{height:6px;background:var(--line);border-radius:3px;margin-top:8px;overflow:hidden}.meter i{display:block;height:100%;background:var(--bar)}
table{width:100%;border-collapse:collapse;font-variant-numeric:tabular-nums}th,td{text-align:left;padding:8px 10px;border-bottom:1px solid var(--line);vertical-align:top}
th{font-size:12px;color:var(--muted);font-weight:600;text-transform:uppercase;letter-spacing:.04em}td.num,th.num{text-align:right}
.st{font-weight:700}.st.pass{color:var(--pass)}.st.fail{color:var(--fail)}.st.warn{color:var(--warn)}.st.skip{color:var(--skip)}
.fail-card{border-left:4px solid var(--fail);margin-bottom:12px}.kv{display:grid;grid-template-columns:90px 1fr;gap:2px 12px;margin:8px 0}
details{margin-top:8px}summary{cursor:pointer;color:var(--muted)}
.timeline{font:12px/1.6 ui-monospace,SFMono-Regular,Menlo,monospace;background:var(--code);border-radius:6px;padding:10px;overflow-x:auto;white-space:pre}
.scroll{overflow-x:auto}
</style></head><body><main>
<div class="card"><div class="head"><div><h1>{{.R.Name}}</h1>
<div class="muted">Target {{.R.Target}}{{if .R.TargetVersion}} · CPMS {{.R.TargetVersion}}{{end}} · {{.R.Protocol}} · run {{.R.RunID}} · {{.R.StartedAt.Format "2006-01-02 15:04:05 MST"}}</div></div>
<span class="badge {{lower .R.Status}}">{{.R.Status}}</span></div>
<div class="grid">
<div class="stat"><span>Virtual chargers</span><b>{{.R.Chargers}}</b></div>
<div class="stat"><span>Duration</span><b>{{.Duration}}</b></div>
<div class="stat"><span>OCPP messages</span><b>{{human .Messages}}</b></div>
<div class="stat"><span>Latency p95</span><b>{{printf "%.0f" .R.Metrics.Latency.P95Ms}} ms</b></div>
<div class="stat"><span>Error rate</span><b>{{pct .R.Metrics.ErrorRate}}</b></div>
<div class="stat"><span>Sessions</span><b>{{index .R.Metrics.Counters "sessions_started"}}</b></div>
</div></div>

<h2>Scores by category</h2>
<div class="cats">{{range .R.Categories}}<div class="card cat"><div class="muted">{{.Name}}</div><b>{{pct .Score}}</b> <span class="muted">{{.Passed}}/{{.Total}} scenarios</span><div class="meter"><i style="width:{{width .Score}}"></i></div></div>{{end}}</div>

{{if .Failures}}<h2>Failures</h2>
{{range .Failures}}<div class="card fail-card"><b>{{.Scenario.Name}}</b> — {{.Check.Name}}
<div class="kv">{{if .Check.Expected}}<span class="muted">Expected</span><span>{{.Check.Expected}}</span>{{end}}{{if .Check.Actual}}<span class="muted">Actual</span><span>{{.Check.Actual}}</span>{{end}}{{if .Check.Message}}<span class="muted">Detail</span><span>{{.Check.Message}}</span>{{end}}</div>
{{range .Check.Samples}}<details><summary>Charger {{.ChargerID}} · {{.Model}} · now {{.State}}</summary><div class="timeline">{{range .Timeline}}{{printf "%8.2fs  %-36s %s" .OffsetSec .Type .Detail}}
{{end}}</div></details>{{end}}</div>{{end}}{{end}}

<h2>Scenarios</h2>
<div class="card scroll"><table><tr><th>Status</th><th>Scenario</th><th>Category</th><th class="num">Duration</th><th>Checks</th></tr>
{{range .R.Scenarios}}<tr><td class="st {{lower .Status}}">{{.Status}}</td><td><b>{{.Name}}</b>{{if .ID}} <span class="muted">{{.ID}}</span>{{end}}<div class="muted">{{.Description}}</div>
{{if .Log}}<details><summary>Action log</summary><div class="timeline">{{range .Log}}{{printf "%7.2fs  %s" .OffsetSec .Message}}
{{end}}</div></details>{{end}}</td><td>{{.Category}}</td><td class="num">{{printf "%.1f" .DurationSec}}s</td>
<td>{{range .Checks}}<div><span class="st {{lower .Status}}">{{.Status}}</span> {{.Name}}{{if .Actual}} <span class="muted">— {{.Actual}}</span>{{end}}</div>{{end}}</td></tr>{{end}}
</table></div>

<h2>OCPP actions</h2>
<div class="card scroll"><table><tr><th>Action</th><th class="num">Sent</th><th class="num">CALLERROR</th><th class="num">Timeouts</th><th class="num">Conn. lost</th><th class="num">p50 ms</th><th class="num">p95 ms</th><th class="num">p99 ms</th><th class="num">max ms</th></tr>
{{range .Actions}}<tr><td>{{.Name}}</td><td class="num">{{.Sent}}</td><td class="num">{{.CallErrors}}</td><td class="num">{{.Timeouts}}</td><td class="num">{{.ConnLost}}</td><td class="num">{{printf "%.1f" .Latency.P50Ms}}</td><td class="num">{{printf "%.1f" .Latency.P95Ms}}</td><td class="num">{{printf "%.1f" .Latency.P99Ms}}</td><td class="num">{{printf "%.1f" .Latency.MaxMs}}</td></tr>{{end}}
</table></div>
<p class="muted">Fleet models: {{range $k, $v := .R.Models}}{{$k}} × {{$v}}; {{end}}</p>
</main></body></html>
`))
