# evtest — EV Charging Reliability Platform

**English** | [Polski](README.pl.md)

> *Before you connect 10,000 chargers to production, connect 10,000 virtual ones.*

`evtest` is a CI/CD + Digital Twin + Chaos Engineering platform for EV charging infrastructure.
It takes a new version of your CPMS (the charging backend), runs a realistic fleet of **virtual
OCPP 1.6J and 2.0.1 chargers** against it, plays scenarios, injects network and hardware faults,
and finally tells you:

**PASS / FAIL + exactly why + where the regression happened.**

```
┌────────────────────────────────────────────────────────────────────────┐
│ evtest demo · CPMS mock-1.1 (buggy)                             ❌ FAIL │
├────────────────────────────────────────────────────────────────────────┤
│ Virtual chargers       50                                              │
│ OCPP messages          2948                                            │
├────────────────────────────────────────────────────────────────────────┤
│ Connectivity           ██████████░░░░░░░░░░    50%  (1/2)              │
│ Core                   ███████████████░░░░░    75%  (3/4)              │
│ Remote Control         ░░░░░░░░░░░░░░░░░░░░     0%  (0/1)              │
├────────────────────────────────────────────────────────────────────────┤
│ 🔴 silent_network_loss: reconnect time (max)                           │
│    actual:   17.54s (p95 17.54s, 10 reconnects)                        │
│    expected: ≤ 15s                                                     │
└────────────────────────────────────────────────────────────────────────┘

silent_network_loss · reconnect time (max)
  Charger: EVT-00014 (generic-ac-22, now online)
  Timeline:
       2.00s  action:disconnect                     — mode silent, for 12s
       9.48s  disconnected                         ping failed: i/o timeout (network stalled)
      10.38s  connect_failed                       dial tcp: network is unreachable (injected)
      14.00s  revert:disconnect
      15.13s  connect_failed                       HTTP 409 during WebSocket upgrade
      19.36s  connect_failed                       HTTP 409 during WebSocket upgrade
      22.83s  connected
      22.83s  reconnected                          back online after 13.354s
```

The detailed documentation in [docs/](docs/) is in Polish.

## What's in the MVP (v1)

| Area | What works |
|---|---|
| **Virtual Charger Fleet** | 1–10,000+ chargers as goroutines; vendor profiles (model, firmware, number of connectors, power); OCPP 1.6J and 2.0.1 through a protocol adapter (version per test, per model, or `auto` – the CPMS negotiates; [docs/protocols.md](docs/protocols.md)); state machine (`Available → Preparing → Charging → SuspendedEV → Finishing → Available`, `Faulted`, `Unavailable`); reconnect with backoff and jitter; offline transaction queue (Start/Stop/MeterValues delivered when the network is back); WebSocket ping/pong |
| **CPMS → charger commands** | RemoteStart/StopTransaction, Reset (Soft/Hard), UnlockConnector, Change/GetConfiguration, TriggerMessage, Set/ClearChargingProfile, GetCompositeSchedule, ChangeAvailability, UpdateFirmware; in 2.0.1 also Get/SetVariables and GetBaseReport/GetReport → NotifyReport; unknown actions → `NotImplemented` |
| **Security Profiles 1–3** | Basic auth with a password per charger, TLS with your own CA, client certificates issued by evtest, password rotation by the CPMS, SecurityEventNotification, `evtest certs` ([docs/security.md](docs/security.md)) |
| **Firmware updates** | UpdateFirmware in 1.6 and 2.0.1: real download through the charger's link, retries, installation after the session ends, reboot into the new version; faults: failed download, bad signature, failed installation, "bricked" charger ([docs/firmware.md](docs/firmware.md)) |
| **Network Fault Injection** | per charger: disconnect (closed, or a *silent* half-open TCP connection), latency + jitter, packet loss (as TCP retransmissions), bandwidth, blackhole, DNS failure, TLS failure, TCP reset, flapping. Plus `evtest proxy` for **real** chargers |
| **Hardware faults** | overtemperature, ground_fault, overcurrent, over/undervoltage, connector_lock, emergency_stop, meter_failure, relay_failure, cp_error, ev_communication, reader_failure, internal_error → the right OCPP error codes |
| **Scenario Engine** | 38 ready-made scenarios with parameters (Core, Remote Control, Smart Charging, Device Model, Security, Firmware, Error Handling, Connectivity, Chaos, Hardware Faults, Performance), suites (`smoke`, `mvp`, `conformance-ocpp16`, `conformance-ocpp201`, `security`, `firmware`, `connectivity`, `chaos`, `hardware`, `load`) and your own timelines in YAML |
| **Test definitions as code** | YAML in the CPMS repository, `${ENV:-default}`, thresholds for the whole run, per scenario and per OCPP action |
| **Conformance** | score per category (`Core 100%`, `Error Handling 71%` …) |
| **Differential testing** | `evtest compare v1.json v2.json` → regressions in latency / error rate / reconnects / statuses, exit 1 |
| **Load / capacity** | `evtest capacity --sizes 100,1000,10000` → table and breaking point |
| **Firmware × CPMS matrix** | `evtest matrix` → CPMS version × model/firmware → result |
| **Reports** | console (dashboard), `report.html`, `junit.xml` (GitHub/GitLab/Jenkins), `result.json`, Markdown summary for pull requests; charger timelines for every failure |
| **Observability** | `--metrics-addr` (Prometheus), `--trace` (every OCPP frame as JSONL), OCPP message id = correlation id `run.charger.seq` |
| **Mock CPMS** | built-in 1.6J/2.0.1 Central System (subprotocol negotiation) with a REST API, TLS, Basic auth and client certificates, a firmware file server, and bugs you can switch on (slow actions, errors, dropped answers, rejected duplicate connections, connection limit, broken firmware downloads) |

## Quick start

You need **Docker or Go 1.24+**. The script picks whichever is available (force one with
`EVTEST_RUNNER=docker` or `go`).

```bash
npm run demo          # end-to-end demo: mock CPMS + 50 virtual chargers → PASS (~2 min)
npm run demo:buggy    # the same against a faulty CPMS → FAIL with timelines
npm run demo:201      # the demo on OCPP 2.0.1
npm run demo:mixed    # mixed fleet: AC chargers on 1.6, DC on 2.0.1
npm run demo:secure   # mixed fleet over TLS + passwords (Security Profile 2)
npm run smoke         # mock CPMS + examples/smoke.yaml
npm run mock          # just the mock CPMS on :9000 (for your own tests)
npm run scenarios     # the scenario library
```

The same without npm: `./run.sh demo`, `./run.sh demo --buggy`, `./run.sh demo --protocol ocpp2.0.1`,
`make demo`, `make demo-buggy`. Change the OCPP version of your own test without editing the YAML:
`evtest run -f test.yaml --protocol ocpp2.0.1` (or `CPMS_PROTOCOL=auto npm run smoke`).
Any CLI command: `./run.sh evtest <command>` or `npm run evtest -- <command>`
(e.g. `./run.sh evtest run -f my-cpms.yaml`). In Docker mode the `CPMS_*`, `STEVE_*` and
`EVTEST_*` variables are passed into the container, and `localhost` in URLs points to your machine –
details in [docs/connecting-cpms.md](docs/connecting-cpms.md).
`package.json` only holds shortcuts – the project has no Node dependencies.

While tests run, a progress line refreshes every second:

```
Total  53% │ [4/9] charging_session  ████░░░░░░░░░░  32% 0:12/~0:38 │ online 50/50 · charging 25 · faulted 0 · msgs 1.2k
```

`Total` is the progress of the whole run, followed by the number and progress of the current
scenario and the fleet state. The scenario time is an upper estimate – a scenario ends earlier once
all its expectations are met. Outside a terminal (CI, output redirected to a file) the status is
printed every 10 s; `EVTEST_PLAIN=1` forces that mode. The report of every run:
`evtest-report/report.html`.

By hand (with Go):

```bash
go build -o evtest ./cmd/evtest
./evtest mock-cpms --addr :9000                                   # terminal 1
CPMS_URL=ws://localhost:9000/ocpp ./evtest run -f examples/smoke.yaml   # terminal 2
./evtest compare v1/result.json v2/result.json                    # differential test of two runs
```

## FAQ

What exactly `evtest` tests, what it does not, how to choose the OCPP version, and how to test a CPMS
with a very large fleet (e.g. a million chargers): [docs/faq.md](docs/faq.md).

## Connecting your own CPMS

**First test against your own test environment, step by step** (10 chargers, about a minute, then
automatically from GitHub): [docs/first-run.md](docs/first-run.md) (in Polish).

`evtest` pretends to be physical chargers: it connects to the CPMS over OCPP (WebSocket) exactly like
chargers in the field and, optionally, calls the CPMS API (preparing data, remote commands). How it
works, what to find out about your CPMS and how to connect it step by step:
[docs/connecting-cpms.md](docs/connecting-cpms.md).

## Testing a real CPMS: SteVe

Besides the mock, `evtest` comes with a ready environment with [SteVe](https://github.com/steve-community/steve),
a popular open-source OCPP 1.6 Central System (MariaDB + SteVe 3.14.1 in Docker):

```bash
npm run steve          # builds and starts SteVe, then runs examples/steve.yaml (20 chargers)
npm run steve:down     # stops SteVe and deletes its database
```

Docker is required. The first start compiles SteVe from source (a few minutes); later starts take
a dozen seconds or so. SteVe's admin panel: http://localhost:8180/steve/manager (`admin` / `1234`).

What `examples/steve.yaml` does:
- registers each charger's RFID tag through SteVe's REST API (`target.provision`),
- runs the `conformance-ocpp16` suite + network loss, a reconnect storm, simultaneous sessions, faults,
- sends remote commands (RemoteStart/Stop, Reset, Unlock) through `/api/v1/operations/*`;
  SteVe always answers HTTP 200, so a charger's refusal is detected with `fail_if`,
- skips `smart_charging_limit` (SKIP): SteVe's API needs a charging profile created beforehand
  in its web panel.

**A bug found in SteVe.** On a fresh database, when a dozen new stations register at the same time,
MariaDB reports a deadlock while saving connectors and SteVe answers the first `StatusNotification`
with `InternalError` (about 2 in 3 runs in our tries). `fleet_bootstrap` then FAILs with the charger
timeline. On the next run (stations already registered) the whole suite passes. It is an example of
a bug that only shows up when a fleet connects at once.

The mock stays the default target of `demo`, `smoke` and the CI tests; SteVe has its own workflow
(`.github/workflows/steve.yml`, run by hand and weekly).

Full description – what SteVe is, its role in the project, how to work with it and how to read the
results: [docs/steve.md](docs/steve.md).

## Test definition

```yaml
name: "Release 5.4.0"

target:
  url: ${CPMS_URL:-ws://localhost:9000/ocpp}   # the charge point id is appended: .../ocpp/EVT-00001
  version: "5.4.0"
  commands:                                     # optional: CPMS API for remote commands
    remote_start:
      url: "https://cpms/api/chargers/{{.ChargerID}}/remote-start"
      body: '{"idTag":"{{.IDTag}}"}'
      headers: { Authorization: "Bearer ${CPMS_TOKEN}" }

fleet:
  chargers: 5000
  ramp_up: 60s
  models:
    - { profile: generic-ac-22, weight: 60, vendor: ABB, model: Terra AC, firmware: 1.8.21 }
    - { profile: generic-dc-150, weight: 40, firmware: 3.2.0 }

thresholds:
  max_error_rate: 0.1%
  max_latency_p95: 500ms
  max_reconnect_time: 30s
  actions:
    StartTransaction: { max_latency_p95: 300ms }

suites: [conformance-ocpp16]

tests:
  - use: reconnect_storm            # a library scenario
    params: { percentage: 100% }
  - use: network_loss
    params: { percentage: 20%, outage: 30s }
  - name: my_custom_chaos           # your own timeline
    actions:
      - { at: 10s, action: disconnect, percentage: 30%, save_as: cut }
      - { at: 15s, action: latency, latency: 5s, where: online }
      - { at: 20s, action: packet_loss, loss: 40%, where: online }
      - { at: 60s, action: clear_network }
      - { at: 60s, action: expect, group: cut, expect: { online: 100% }, within: 60s }
      - { at: 90s, action: charging_start, percentage: 50%, where: idle }
```

Full reference of actions, expectations and thresholds, and the catalog of all scenarios:
[docs/scenarios.md](docs/scenarios.md).

## CI/CD

In the CPMS repository one step is enough – the action builds evtest, runs the test, compares it with
the last run on `main` and comments the result on the pull request:

```yaml
- uses: dbqm45/ev-testing@v0.1
  with:
    definition: evtest/smoke.yaml
    target-url: ws://localhost:8180/ocpp
    baseline-branch: main
```

To test an environment (e.g. QA) without touching the CPMS repositories, use the `evtest QA`
workflow of this repository ([.github/workflows/qa.yml](.github/workflows/qa.yml)).
GitLab, Jenkins and others: the `ghcr.io/dbqm45/ev-testing` image or the binaries from the GitHub
Release, plus `evtest summary` (Markdown for comments). Everything in [docs/ci.md](docs/ci.md),
examples in [examples/ci/](examples/ci/).

Exit codes: `0` PASS/WARN, `1` FAIL (or a regression in `compare`), `2` configuration error.

## Architecture

```
            evtest run / capacity / matrix / compare
                          │
                 ┌────────▼────────┐        ┌──────────────┐
                 │ Scenario Engine │───────▶│  Reports     │ console · HTML · JUnit · JSON · Markdown
                 │ (YAML, library) │        └──────────────┘
                 └───┬─────────┬───┘
                     │         │ metrics hub (global + per scenario) ──▶ Prometheus
              ┌──────▼───┐  ┌──▼──────────────┐
              │  Fleet   │  │ CPMS commands   │ HTTP → CPMS API (remote start, reset…)
              │ Manager  │  └─────────────────┘
              └────┬─────┘
       ┌───────────┼───────────┐
  ┌────▼────┐ ┌────▼────┐ ┌────▼────┐   Virtual chargers (OCPP 1.6J / 2.0.1 adapters,
  │ EVT-001 │ │ EVT-002 │ │ EVT-…   │   sessions, offline queue, faults, firmware, security)
  └────┬────┘ └────┬────┘ └────┬────┘
  ┌────▼───────────▼───────────▼────┐
  │  Fault injection link (per charger): down · silent · latency · loss ·
  │  bandwidth · blackhole · DNS · TLS · TCP RST
  └────────────────┬────────────────┘
                   ▼
                 CPMS  (your system or `evtest mock-cpms`)
```

Details: [docs/architecture.md](docs/architecture.md). Roadmap (CPMS chaos, 100k chargers,
production replay, OCPP 2.1, OCPI, digital twin, AI): [docs/roadmap.md](docs/roadmap.md).

## Repository layout

```
cmd/evtest/            CLI
internal/charger/      virtual charger + protocol adapters (proto16.go, proto201.go)
internal/fleet/        fleet, profiles, selection
internal/netfault/     network fault injection + proxy for real chargers
internal/scenario/     test definitions, engine, scenario library (library/*.yaml)
internal/report/       results, thresholds, console, HTML, JUnit, Markdown, comparisons
internal/metrics/      histograms, counters, Prometheus
internal/mockcpms/     reference Central System with injectable bugs
internal/ocpp/         OCPP-J framing and messages of 1.6 (v16) and 2.0.1 (v201)
internal/pki/          test CA and certificates for security profiles 2 and 3
examples/              smoke, release, chaos, capacity, matrix, CI templates
tests/                 definitions run by this repository's workflows (QA)
scripts/               versioning and releases (Conventional Commits, changelog)
```

## Development

```bash
go test -race ./...          # unit + end-to-end (fleet vs mock CPMS, a few minutes)
go test -short ./...         # without the end-to-end tests
```

### Versions and releases

The version (`evtest version`) is bumped automatically after every merge to `main`, based on pull
request titles in the [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) format
(`feat: …` → new feature, `fix: …` → bug fix); the workflow adds an entry to
[CHANGELOG.md](CHANGELOG.md), tags `vX.Y.Z` and creates a GitHub Release. Rules:
[RELEASING.md](RELEASING.md).

```bash
npm run hooks:install                          # once per clone: check commit messages
npm run lint:commit -- "feat(charger): …"      # check a pull request title
npm run release -- --dry-run                   # what the next version would be
```
