// Command evtest is a CI/CD, chaos and load testing platform for EV charging
// backends (CPMS). It spins up a fleet of virtual OCPP chargers, runs
// scenarios with injected faults and reports PASS/FAIL.
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/dbqm45/ev-testing/internal/charger"
	"github.com/dbqm45/ev-testing/internal/fleet"
	"github.com/dbqm45/ev-testing/internal/mockcpms"
	"github.com/dbqm45/ev-testing/internal/netfault"
	"github.com/dbqm45/ev-testing/internal/pki"
	"github.com/dbqm45/ev-testing/internal/report"
	"github.com/dbqm45/ev-testing/internal/scenario"
	"github.com/dbqm45/ev-testing/internal/units"
	"golang.org/x/term"
)

// Exit codes.
const (
	exitPass  = 0
	exitFail  = 1
	exitError = 2
)

const usage = `evtest — virtual charger fleets, chaos and conformance testing for CPMS

Usage:
  evtest run       -f test.yaml [flags]     run a test definition, exit 1 on FAIL
  evtest validate  -f test.yaml             check a definition without running it
  evtest scenarios [-suite name]            list the scenario library
  evtest compare   baseline.json candidate.json [--tolerance 20%]
                                            differential test of two runs
  evtest summary   [--baseline b.json] result.json
                                            Markdown summary for PR comments and CI job summaries
  evtest capacity  -f test.yaml --sizes 100,1000,5000
                                            find the fleet size where the CPMS breaks
  evtest matrix    -f matrix.yaml           CPMS version × charger model compatibility
  evtest mock-cpms [--addr :9000] [flags]   start the bundled OCPP 1.6/2.0.1 Central System
  evtest proxy     --listen :9100 --upstream cpms:9000 [--api :9101]
                                            fault injection proxy for real chargers
  evtest demo      [--buggy]                end-to-end demo against an in-process mock CPMS
  evtest certs     [--out certs]            test CA and server certificate for Security Profiles 2/3

Run "evtest <command> -h" for the flags of a command.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(exitError)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var code int
	args := os.Args[2:]
	switch os.Args[1] {
	case "run":
		code = cmdRun(ctx, args)
	case "validate":
		code = cmdValidate(args)
	case "scenarios":
		code = cmdScenarios(args)
	case "compare":
		code = cmdCompare(args)
	case "capacity":
		code = cmdCapacity(ctx, args)
	case "matrix":
		code = cmdMatrix(ctx, args)
	case "mock-cpms":
		code = cmdMock(ctx, args)
	case "proxy":
		code = cmdProxy(ctx, args)
	case "demo":
		code = cmdDemo(ctx, args)
	case "certs":
		code = cmdCerts(args)
	case "summary":
		code = cmdSummary(args)
	case "-h", "--help", "help":
		fmt.Print(usage)
	case "version", "--version":
		fmt.Println("evtest", version)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		code = exitError
	}
	os.Exit(code)
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, "error:", err)
	return exitError
}

func newLogger(verbose bool) *slog.Logger {
	level := slog.LevelWarn
	if verbose {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

type runFlags struct {
	file        string
	reportDir   string
	target      string
	version     string
	protocol    string
	chargers    int
	only        string
	metricsAddr string
	trace       string
	quiet       bool
	verbose     bool
}

func (rf *runFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&rf.file, "f", "", "test definition (YAML)")
	fs.StringVar(&rf.reportDir, "report-dir", "evtest-report", "directory for result.json, report.html and junit.xml (empty = none)")
	fs.StringVar(&rf.target, "target", "", "override target.url")
	fs.StringVar(&rf.version, "target-version", "", "override target.version (shown in reports, used by compare)")
	fs.StringVar(&rf.protocol, "protocol", "", "override target.protocol: ocpp1.6, ocpp2.0.1 or auto")
	fs.IntVar(&rf.chargers, "chargers", 0, "override fleet.chargers")
	fs.StringVar(&rf.only, "only", "", "comma separated scenario names or ids to run")
	fs.StringVar(&rf.metricsAddr, "metrics-addr", "", "expose live Prometheus metrics, e.g. :9464")
	fs.StringVar(&rf.trace, "trace", "", "write every OCPP frame to this JSONL file")
	fs.BoolVar(&rf.quiet, "q", false, "no progress output")
	fs.BoolVar(&rf.verbose, "v", false, "debug logging")
}

func (rf *runFlags) load() (*scenario.Definition, error) {
	if rf.file == "" {
		return nil, errors.New("-f test.yaml is required")
	}
	def, err := scenario.Load(rf.file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rf.file, err)
	}
	if _, err := charger.Offer(rf.protocol); err != nil {
		return nil, fmt.Errorf("--protocol: %w", err)
	}
	rf.apply(def)
	// Set by run.sh when evtest runs in Docker: localhost is the container
	// there, so a CPMS on the host is reached through this alias instead.
	if alias := os.Getenv("EVTEST_HOST_ALIAS"); alias != "" {
		if n := def.RewriteLocalhost(alias); n > 0 {
			fmt.Fprintf(os.Stderr, "note: evtest runs in a container, %d localhost URL(s) now point to %s\n", n, alias)
		}
	}
	return def, nil
}

func (rf *runFlags) apply(def *scenario.Definition) {
	if rf.target != "" {
		def.Target.URL = rf.target
	}
	if rf.version != "" {
		def.Target.Version = rf.version
	}
	if rf.protocol != "" {
		def.Target.Protocol = rf.protocol
	}
	if rf.chargers > 0 {
		def.Fleet.Chargers = rf.chargers
	}
}

func (rf *runFlags) options() (scenario.Options, func(), error) {
	opts := scenario.Options{Logger: newLogger(rf.verbose), Progress: os.Stdout, MetricsAddr: rf.metricsAddr}
	opts.Live, opts.Width = terminal()
	if rf.quiet {
		opts.Progress = nil
	}
	if rf.only != "" {
		opts.Only = strings.Split(rf.only, ",")
	}
	cleanup := func() {}
	if rf.trace != "" {
		t, err := newTraceWriter(rf.trace)
		if err != nil {
			return opts, nil, err
		}
		opts.Tracer = t
		cleanup = func() { t.Close() }
	}
	return opts, cleanup, nil
}

// terminal reports whether stdout is an interactive terminal (live progress
// bar) and how wide it is. EVTEST_PLAIN=1 forces plain, log friendly output.
func terminal() (bool, func() int) {
	fd := int(os.Stdout.Fd())
	if os.Getenv("EVTEST_PLAIN") != "" || !term.IsTerminal(fd) {
		return false, nil
	}
	return true, func() int {
		w, _, err := term.GetSize(fd)
		if err != nil || w <= 0 {
			return 100
		}
		return w
	}
}

func writeReports(dir string, res *report.Result) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := res.WriteJSON(filepath.Join(dir, "result.json")); err != nil {
		return err
	}
	if err := report.WriteJUnit(filepath.Join(dir, "junit.xml"), res); err != nil {
		return err
	}
	return report.WriteHTML(filepath.Join(dir, "report.html"), res)
}

func statusCode(s report.Status) int {
	if s == report.Fail || s == report.Error {
		return exitFail
	}
	return exitPass
}

func cmdRun(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	var rf runFlags
	rf.register(fs)
	fs.Parse(args)
	def, err := rf.load()
	if err != nil {
		return fail(err)
	}
	opts, cleanup, err := rf.options()
	if err != nil {
		return fail(err)
	}
	defer cleanup()
	res, err := scenario.Run(ctx, def, opts)
	if err != nil {
		return fail(err)
	}
	report.WriteConsole(os.Stdout, res)
	if rf.verbose {
		report.WriteActionTable(os.Stdout, res)
	}
	if err := writeReports(rf.reportDir, res); err != nil {
		return fail(err)
	}
	if rf.reportDir != "" {
		fmt.Printf("\nReports: %s/{report.html,junit.xml,result.json}\n", rf.reportDir)
	}
	return statusCode(res.Status)
}

func cmdValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ExitOnError)
	file := fs.String("f", "", "test definition (YAML)")
	fs.Parse(args)
	if *file == "" && fs.NArg() > 0 {
		*file = fs.Arg(0)
	}
	def, err := scenario.Load(*file)
	if err != nil {
		return fail(err)
	}
	scs, _ := def.Resolve()
	fmt.Printf("%s: OK — %d chargers, %d scenarios\n", *file, def.Fleet.Chargers, len(scs))
	for _, sc := range scs {
		fmt.Printf("  %-10s %-28s %d actions\n", sc.ID, sc.Name, len(sc.Actions))
	}
	return exitPass
}

func cmdScenarios(args []string) int {
	fs := flag.NewFlagSet("scenarios", flag.ExitOnError)
	suite := fs.String("suite", "", "only scenarios of this suite")
	fs.Parse(args)
	lib := scenario.Library()
	entries := lib.All()
	if *suite != "" {
		entries = lib.Suite(*suite)
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tNAME\tCATEGORY\tSUITES\tPARAMS")
	for _, e := range entries {
		var params []string
		for k, v := range e.Params {
			params = append(params, fmt.Sprintf("%s=%v", k, v))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.ID, e.Name, e.Category, strings.Join(e.Tags, ","), strings.Join(sortStrings(params), " "))
	}
	tw.Flush()
	fmt.Printf("\nSuites: %s\nUse a scenario: scenarios: [{use: network_loss, params: {percentage: 30%%}}]\n", strings.Join(lib.Suites(), ", "))
	return exitPass
}

func sortStrings(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}

func cmdCompare(args []string) int {
	fs := flag.NewFlagSet("compare", flag.ExitOnError)
	tol := fs.String("tolerance", "20%", "allowed degradation before a metric counts as regression")
	verbose := fs.Bool("v", false, "list every metric, not only notable changes")
	out := fs.String("o", "", "write the comparison as JSON")
	fs.Parse(args)
	if fs.NArg() != 2 {
		return fail(errors.New("usage: evtest compare baseline.json candidate.json"))
	}
	t, err := units.ParsePercent(*tol)
	if err != nil {
		return fail(err)
	}
	base, err := report.Load(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	cand, err := report.Load(fs.Arg(1))
	if err != nil {
		return fail(err)
	}
	c := report.Compare(base, cand, report.CompareOptions{Tolerance: t.Fraction()})
	report.WriteComparison(os.Stdout, c, *verbose)
	if *out != "" {
		data, _ := json.MarshalIndent(c, "", "  ")
		if err := os.WriteFile(*out, data, 0o644); err != nil {
			return fail(err)
		}
	}
	if c.Regressions > 0 {
		return exitFail
	}
	return exitPass
}

func cmdCapacity(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("capacity", flag.ExitOnError)
	var rf runFlags
	rf.register(fs)
	sizes := fs.String("sizes", "100,500,1000", "fleet sizes to try, ascending")
	keepGoing := fs.Bool("keep-going", false, "continue after the first failing size")
	fs.Parse(args)
	rf.quiet = true
	type row struct {
		size int
		res  *report.Result
	}
	var rows []row
	for _, s := range strings.Split(*sizes, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || n <= 0 {
			return fail(fmt.Errorf("invalid size %q", s))
		}
		rf.chargers = n
		def, err := rf.load()
		if err != nil {
			return fail(err)
		}
		opts, cleanup, err := rf.options()
		if err != nil {
			return fail(err)
		}
		fmt.Printf("▶ %d chargers ... ", n)
		res, err := scenario.Run(ctx, def, opts)
		cleanup()
		if err != nil {
			return fail(err)
		}
		fmt.Println(res.Status)
		rows = append(rows, row{n, res})
		if rf.reportDir != "" {
			writeReports(filepath.Join(rf.reportDir, fmt.Sprintf("size-%d", n)), res)
		}
		if (res.Status == report.Fail) && !*keepGoing || ctx.Err() != nil {
			break
		}
	}
	fmt.Println()
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "CHARGERS\tRESULT\tLATENCY p95\tERROR RATE\tRECONNECT p95\tMSG/S")
	breaking := 0
	lastGood := 0
	for _, r := range rows {
		m := r.res.Metrics
		fmt.Fprintf(tw, "%d\t%s %s\t%.0f ms\t%s\t%.0f ms\t%.0f\n", r.size, statusIcon(r.res.Status), r.res.Status,
			m.Latency.P95Ms, units.FormatPercent(m.ErrorRate), m.Reconnect.P95Ms, m.Throughput)
		if r.res.Status == report.Fail && breaking == 0 {
			breaking = r.size
		}
		if r.res.Status != report.Fail && breaking == 0 {
			lastGood = r.size
		}
	}
	tw.Flush()
	if breaking > 0 {
		fmt.Printf("\nBreaking point between %d and %d chargers.\n", lastGood, breaking)
		return exitFail
	}
	fmt.Println("\nNo breaking point found in the tested range.")
	return exitPass
}

func statusIcon(s report.Status) string {
	switch s {
	case report.Pass:
		return "✅"
	case report.Warn:
		return "⚠️"
	}
	return "❌"
}

func cmdMatrix(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("matrix", flag.ExitOnError)
	var rf runFlags
	rf.register(fs)
	fs.Parse(args)
	rf.quiet = true
	base, err := rf.load()
	if err != nil {
		return fail(err)
	}
	if base.Matrix == nil || len(base.Matrix.Targets) == 0 {
		return fail(errors.New("definition has no matrix.targets"))
	}
	models := base.Matrix.Models
	if len(models) == 0 {
		models = base.Fleet.Models
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "CPMS\tCHARGER MODEL\tFIRMWARE\tPROTOCOL\tRESULT\tSCORE")
	code := exitPass
	for _, t := range base.Matrix.Targets {
		for _, m := range models {
			def, err := rf.load()
			if err != nil {
				return fail(err)
			}
			def.Target.URL, def.Target.Version = t.URL, t.Version
			if def.Target.Version == "" {
				def.Target.Version = t.Name
			}
			m.Weight = 1
			def.Fleet.Models = []fleet.ModelSpec{m}
			opts, cleanup, err := rf.options()
			if err != nil {
				return fail(err)
			}
			res, err := scenario.Run(ctx, def, opts)
			cleanup()
			if err != nil {
				return fail(err)
			}
			passed, total := 0, 0
			for _, c := range res.Categories {
				passed += c.Passed
				total += c.Total
			}
			fw := m.Overrides.Firmware
			if fw == "" {
				fw = charger.Builtin()[m.Profile].Firmware
			}
			name := m.Profile
			if m.Overrides.Name != "" {
				name = m.Overrides.Name
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s %s\t%d/%d\n", def.Target.Version, name, fw, res.Protocol,
				statusIcon(res.Status), res.Status, passed, total)
			if rf.reportDir != "" {
				writeReports(filepath.Join(rf.reportDir, safeName(def.Target.Version+"_"+name+"_"+fw)), res)
			}
			if res.Status == report.Fail {
				code = exitFail
			}
			if ctx.Err() != nil {
				tw.Flush()
				return exitError
			}
		}
	}
	tw.Flush()
	return code
}

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '/' || r == ' ' || r == ':' || r == '\\' {
			return '_'
		}
		return r
	}, s)
}

func cmdMock(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("mock-cpms", flag.ExitOnError)
	addr := fs.String("addr", ":9000", "listen address")
	mf := registerMockFlags(fs)
	verbose := fs.Bool("v", false, "log connections")
	fs.Parse(args)
	opts, err := mf.options()
	if err != nil {
		return fail(err)
	}
	opts.Logger = newLogger(*verbose)
	srv := mockcpms.New(opts)
	ws, web := "ws", "http"
	if opts.TLS != nil {
		ws, web = "wss", "https"
	}
	fmt.Printf("mock CPMS (%s) listening on %s\n  OCPP:    %s://localhost%s/ocpp/{chargePointId}\n  API:     %s://localhost%s/api/chargers\n  metrics: %s://localhost%s/metrics\n",
		strings.Join(opts.Protocols, ", "), *addr, ws, *addr, web, *addr, web, *addr)
	if err := srv.ListenAndServe(ctx, *addr); err != nil {
		return fail(err)
	}
	return exitPass
}

type mockFlags struct {
	heartbeat       *int
	ping            *time.Duration
	latency         *time.Duration
	slow            *string
	errorRate       *string
	drop            *string
	rejectDuplicate *bool
	maxConn         *int
	bootStatus      *string
	lenient         *bool
	baseReport      *bool
	tlsCert         *string
	tlsKey          *string
	clientCA        *string
	password        *string
	fwSize          *int
	fwErrorRate     *string
	protocols       *string
}

func registerMockFlags(fs *flag.FlagSet) *mockFlags {
	return &mockFlags{
		heartbeat:       fs.Int("heartbeat", 60, "heartbeat interval (s) returned in BootNotification"),
		ping:            fs.Duration("ping-interval", 30*time.Second, "WebSocket ping interval"),
		latency:         fs.Duration("latency", 0, "added to every response"),
		slow:            fs.String("slow", "", "extra latency per action, e.g. StopTransaction=3s,MeterValues=500ms"),
		errorRate:       fs.String("error-rate", "", "answer with InternalError, e.g. StartTransaction=5%,*=1%"),
		drop:            fs.String("drop", "", "never answer, e.g. Heartbeat=10%"),
		rejectDuplicate: fs.Bool("reject-duplicate", false, "BUG: refuse reconnects while the old connection is still registered (HTTP 409)"),
		maxConn:         fs.Int("max-connections", 0, "refuse connections beyond this number"),
		bootStatus:      fs.String("boot-status", "Accepted", "BootNotification status: Accepted, Pending or Rejected"),
		lenient:         fs.Bool("lenient", false, "BUG: accept payloads with missing required fields"),
		tlsCert:         fs.String("tls-cert", "", "serve wss with this certificate (PEM; see evtest certs)"),
		tlsKey:          fs.String("tls-key", "", "key of --tls-cert"),
		clientCA:        fs.String("client-ca", "", "require charger client certificates signed by this CA, CN = charger id (security profile 3)"),
		password:        fs.String("password", "", "require HTTP Basic auth with this password, {id} = charger id (security profiles 1 and 2)"),
		fwSize:          fs.Int("firmware-size", 128<<10, "size in bytes of firmware files served at /firmware/{name}"),
		fwErrorRate:     fs.String("firmware-error-rate", "", "BUG: answer this share of firmware downloads with HTTP 500, e.g. 20%"),
		baseReport:      fs.Bool("base-report-on-boot", false, "ask OCPP 2.0.1 chargers for their device model (GetBaseReport) after BootNotification, as many CSMS do"),
		protocols:       fs.String("protocols", "ocpp2.0.1,ocpp1.6", "supported OCPP versions in order of preference"),
	}
}

func (m *mockFlags) options() (mockcpms.Options, error) {
	o := mockcpms.Options{HeartbeatInterval: *m.heartbeat, PingInterval: *m.ping, Latency: *m.latency,
		RejectDuplicate: *m.rejectDuplicate, MaxConnections: *m.maxConn, BootStatus: *m.bootStatus, Lenient: *m.lenient,
		BaseReportOnBoot: *m.baseReport, Password: *m.password, FirmwareSize: *m.fwSize}
	if *m.fwErrorRate != "" {
		r, err := units.ParsePercent(*m.fwErrorRate)
		if err != nil {
			return o, fmt.Errorf("--firmware-error-rate: %w", err)
		}
		o.FirmwareErrorRate = r.Fraction()
	}
	if (*m.tlsCert == "") != (*m.tlsKey == "") {
		return o, errors.New("--tls-cert and --tls-key go together")
	}
	if *m.tlsCert != "" {
		cert, err := tls.LoadX509KeyPair(*m.tlsCert, *m.tlsKey)
		if err != nil {
			return o, err
		}
		o.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		if *m.clientCA != "" {
			pool, err := pki.LoadPool(*m.clientCA)
			if err != nil {
				return o, fmt.Errorf("--client-ca: %w", err)
			}
			o.TLS.ClientCAs, o.TLS.ClientAuth = pool, tls.RequireAndVerifyClientCert
		}
	} else if *m.clientCA != "" {
		return o, errors.New("--client-ca needs --tls-cert and --tls-key")
	}
	for _, p := range strings.Split(*m.protocols, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if p != charger.ProtocolOCPP16 && p != charger.ProtocolOCPP201 {
			return o, fmt.Errorf("unsupported protocol %q in --protocols (supported: %s, %s)", p, charger.ProtocolOCPP16, charger.ProtocolOCPP201)
		}
		o.Protocols = append(o.Protocols, p)
	}
	var err error
	if o.Slow, err = parseDurations(*m.slow); err != nil {
		return o, err
	}
	if o.ErrorRate, err = parseRates(*m.errorRate); err != nil {
		return o, err
	}
	if o.DropRate, err = parseRates(*m.drop); err != nil {
		return o, err
	}
	return o, nil
}

func parseKV(s string) (map[string]string, error) {
	out := map[string]string{}
	if strings.TrimSpace(s) == "" {
		return out, nil
	}
	for _, part := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			return nil, fmt.Errorf("expected Action=value, got %q", part)
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out, nil
}

func parseDurations(s string) (map[string]time.Duration, error) {
	kv, err := parseKV(s)
	if err != nil {
		return nil, err
	}
	out := map[string]time.Duration{}
	for k, v := range kv {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, err
		}
		out[k] = d
	}
	return out, nil
}

func parseRates(s string) (map[string]float64, error) {
	kv, err := parseKV(s)
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for k, v := range kv {
		p, err := units.ParsePercent(v)
		if err != nil {
			return nil, err
		}
		out[k] = p.Fraction()
	}
	return out, nil
}

func cmdProxy(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("proxy", flag.ExitOnError)
	listen := fs.String("listen", ":9100", "address chargers connect to")
	upstream := fs.String("upstream", "", "CPMS host:port")
	api := fs.String("api", ":9101", "control API address (GET/PUT /conditions, POST /reset)")
	fs.Parse(args)
	if *upstream == "" {
		return fail(errors.New("--upstream is required"))
	}
	link := netfault.NewLink()
	p := &netfault.Proxy{Listen: *listen, Upstream: *upstream, Link: link, Logger: newLogger(true)}
	ln, err := net.Listen("tcp", *api)
	if err != nil {
		return fail(err)
	}
	go http.Serve(ln, netfault.ControlHandler(link))
	fmt.Printf("fault injection proxy %s → %s\ncontrol API: curl -X PUT localhost%s/conditions -d '{\"latency\":\"500ms\",\"loss_percent\":10}'\n", *listen, *upstream, *api)
	if err := p.Serve(ctx); err != nil {
		return fail(err)
	}
	return exitPass
}

// traceWriter writes OCPP frames as JSON lines. The file doubles as a
// recording for future production replay.
type traceWriter struct {
	mu  sync.Mutex
	f   *os.File
	enc *json.Encoder
}

func newTraceWriter(path string) (*traceWriter, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &traceWriter{f: f, enc: json.NewEncoder(f)}, nil
}

func (t *traceWriter) Trace(chargerID, dir string, frame []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.enc.Encode(struct {
		TS      time.Time       `json:"ts"`
		Charger string          `json:"charger"`
		Dir     string          `json:"dir"`
		Frame   json.RawMessage `json:"frame"`
	}{time.Now().UTC(), chargerID, dir, validJSON(frame)})
}

func validJSON(b []byte) json.RawMessage {
	if json.Valid(b) {
		return b
	}
	q, _ := json.Marshal(string(b))
	return q
}

func (t *traceWriter) Close() { t.f.Close() }
