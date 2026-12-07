# evtest — EV Charging Reliability Platform

[English](README.md) | **Polski**

> *Before you connect 10,000 chargers to production, connect 10,000 virtual ones.*

`evtest` to platforma CI/CD + Digital Twin + Chaos Engineering dla infrastruktury ładowania EV.
Dostaje nową wersję CPMS (backendu), uruchamia realistyczną flotę **wirtualnych ładowarek OCPP 1.6J i 2.0.1**,
wykonuje scenariusze, wstrzykuje awarie sieci i sprzętu, a na końcu mówi:

**PASS / FAIL + dokładnie dlaczego + gdzie wystąpiła regresja.**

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

## Co jest w MVP (v1)

| Obszar | Co działa |
|---|---|
| **Virtual Charger Fleet** | 1–10 000+ ładowarek jako gorutyny; profile producentów (model, firmware, liczba złączy, moc), OCPP 1.6J i 2.0.1 przez adapter protokołu (wersja per test, per model albo `auto` – negocjuje CPMS; [docs/protocols.md](docs/protocols.md)), maszyna stanów (`Available → Preparing → Charging → SuspendedEV → Finishing → Available`, `Faulted`, `Unavailable`), reconnect z backoffem i jitterem, kolejka offline transakcji (Start/Stop/MeterValues dostarczane po powrocie sieci), ping/pong WebSocket |
| **Komendy CPMS → ładowarka** | RemoteStart/StopTransaction, Reset (Soft/Hard), UnlockConnector, Change/GetConfiguration, TriggerMessage, Set/ClearChargingProfile, GetCompositeSchedule, ChangeAvailability, UpdateFirmware; w 2.0.1 także Get/SetVariables i GetBaseReport/GetReport → NotifyReport; nieznane akcje → `NotImplemented` |
| **Security Profiles 1–3** | Basic auth z hasłem per ładowarka, TLS z własnym CA, certyfikaty klienta wystawiane przez evtest, rotacja hasła przez CPMS, SecurityEventNotification, `evtest certs` ([docs/security.md](docs/security.md)) |
| **Aktualizacja firmware** | UpdateFirmware w 1.6 i 2.0.1: prawdziwe pobieranie przez łącze ładowarki, ponowienia, instalacja po zakończeniu sesji, restart z nową wersją; awarie: nieudane pobranie, zły podpis, nieudana instalacja, „zbrickowana” ładowarka ([docs/firmware.md](docs/firmware.md)) |
| **Network Fault Injection** | per ładowarka: disconnect (z zamknięciem lub *cichy* half-open TCP), latency + jitter, packet loss (jako retransmisje TCP), bandwidth, blackhole, DNS failure, TLS failure, TCP reset, flapping. Dodatkowo `evtest proxy` dla **prawdziwych** ładowarek |
| **Hardware faults** | overtemperature, ground_fault, overcurrent, over/undervoltage, connector_lock, emergency_stop, meter_failure, relay_failure, cp_error, ev_communication, reader_failure, internal_error → właściwe kody błędów OCPP |
| **Scenario Engine** | 38 gotowych scenariuszy z parametrami (Core, Remote Control, Smart Charging, Device Model, Security, Firmware, Error Handling, Connectivity, Chaos, Hardware Faults, Performance), zestawy (`smoke`, `mvp`, `conformance-ocpp16`, `conformance-ocpp201`, `security`, `firmware`, `connectivity`, `chaos`, `hardware`, `load`) oraz własne osie czasu w YAML |
| **Test definition jako kod** | YAML w repo CPMS, `${ENV:-default}`, progi globalne i per scenariusz, per akcja OCPP |
| **Conformance** | scoring per kategoria (`Core 100%`, `Error Handling 71%` …) |
| **Differential testing** | `evtest compare v1.json v2.json` → regresje latency / error rate / reconnect / statusów, exit 1 |
| **Load / capacity** | `evtest capacity --sizes 100,1000,10000` → tabela i punkt załamania |
| **Firmware × CPMS matrix** | `evtest matrix` → wersja CPMS × model/firmware → wynik |
| **Raporty** | konsola (dashboard), `report.html`, `junit.xml` (GitHub/GitLab/Jenkins), `result.json`, podsumowanie Markdown do pull requestów; osie czasu ładowarek przy każdej awarii |
| **Observability** | `--metrics-addr` (Prometheus), `--trace` (każda ramka OCPP w JSONL), ID wiadomości OCPP = correlation ID `run.charger.seq` |
| **Mock CPMS** | wbudowany Central System 1.6J/2.0.1 (negocjacja subprotokołu) z REST API, TLS, Basic auth i certyfikatami klienta, serwerem plików firmware oraz celowo włączanymi błędami (wolne akcje, błędy, gubienie odpowiedzi, odrzucanie duplikatów połączeń, limit połączeń, psute pobrania firmware) |

## Szybki start

Wymagany jest **Docker albo Go 1.24+**. Skrypt sam wybierze, co jest dostępne (wymuszenie:
`EVTEST_RUNNER=docker` lub `go`).

```bash
npm run demo          # demo end-to-end: mock CPMS + 50 wirtualnych ładowarek → PASS (~2 min)
npm run demo:buggy    # to samo przeciw wadliwemu CPMS → FAIL z osiami czasu
npm run demo:201      # demo na OCPP 2.0.1
npm run demo:mixed    # flota mieszana: ładowarki AC na 1.6, DC na 2.0.1
npm run demo:secure   # flota mieszana przez TLS + hasła (Security Profile 2)
npm run smoke         # mock CPMS + examples/smoke.yaml
npm run mock          # sam mock CPMS na :9000 (dla własnych testów)
npm run scenarios     # biblioteka scenariuszy
```

To samo bez npm: `./run.sh demo`, `./run.sh demo --buggy`, `./run.sh demo --protocol ocpp2.0.1`,
`make demo`, `make demo-buggy`. Wersję OCPP własnego testu zmienisz bez edycji YAML:
`evtest run -f test.yaml --protocol ocpp2.0.1` (albo `CPMS_PROTOCOL=auto npm run smoke`).
Dowolna komenda CLI: `./run.sh evtest <komenda>` albo `npm run evtest -- <komenda>`
(np. `./run.sh evtest run -f my-cpms.yaml`). W trybie Docker zmienne `CPMS_*`, `STEVE_*`,
`EVTEST_*` trafiają do kontenera, a `localhost` w adresach wskazuje na Twój komputer –
szczegóły w [docs/connecting-cpms.md](docs/connecting-cpms.md).
`package.json` zawiera tylko skróty – projekt nie ma zależności Node.

W trakcie testów widać linię postępu odświeżaną co sekundę:

```
Total  53% │ [4/9] charging_session  ████░░░░░░░░░░  32% 0:12/~0:38 │ online 50/50 · charging 25 · faulted 0 · msgs 1.2k
```

`Total` to postęp całego przebiegu, dalej numer i postęp bieżącego scenariusza oraz stan floty.
Czas scenariusza to górne oszacowanie – scenariusz kończy się wcześniej, gdy wszystkie oczekiwania
są spełnione. Poza terminalem (CI, przekierowanie do pliku) status jest wypisywany co 10 s;
`EVTEST_PLAIN=1` wymusza ten tryb. Raport po każdym przebiegu: `evtest-report/report.html`.

Ręcznie (z Go):

```bash
go build -o evtest ./cmd/evtest
./evtest mock-cpms --addr :9000                                   # terminal 1
CPMS_URL=ws://localhost:9000/ocpp ./evtest run -f examples/smoke.yaml   # terminal 2
./evtest compare v1/result.json v2/result.json                    # test różnicowy dwóch przebiegów
```

## FAQ

Co dokładnie testuje `evtest`, czego nie testuje, jak wybrać wersję OCPP i jak przetestować CPMS na bardzo dużej flocie
(np. milion ładowarek): [docs/faq.md](docs/faq.md).

## Podłączanie własnego CPMS

**Pierwszy test na Waszym środowisku testowym krok po kroku** (10 ładowarek, około minuty, potem
automatycznie z GitHuba): [docs/first-run.md](docs/first-run.md).

`evtest` udaje fizyczne ładowarki: łączy się z CPMS przez OCPP (WebSocket) dokładnie tak jak
stacje w terenie, a opcjonalnie wywołuje API CPMS (przygotowanie danych, komendy zdalne).
Jak to działa, co ustalić o swoim CPMS i jak go podłączyć krok po kroku:
[docs/connecting-cpms.md](docs/connecting-cpms.md).

## Testowanie prawdziwego CPMS: SteVe

Oprócz mocka `evtest` ma gotowe środowisko z [SteVe](https://github.com/steve-community/steve)
– popularnym open-source'owym Central System OCPP 1.6 (MariaDB + SteVe 3.14.1 w Dockerze):

```bash
npm run steve          # buduje i uruchamia SteVe, potem examples/steve.yaml (20 ładowarek)
npm run steve:down     # zatrzymuje SteVe i usuwa jego bazę
```

Wymagany jest Docker. Pierwsze uruchomienie kompiluje SteVe ze źródeł (kilka minut), kolejne
startują w kilkanaście sekund. Panel SteVe: http://localhost:8180/steve/manager (`admin` / `1234`).

Co robi `examples/steve.yaml`:
- rejestruje tag RFID każdej ładowarki przez REST API SteVe (`target.provision`),
- testuje zestaw `conformance-ocpp16` + utratę sieci, reconnect storm, jednoczesne sesje, awarie,
- komendy zdalne (RemoteStart/Stop, Reset, Unlock) wysyła przez `/api/v1/operations/*`;
  SteVe zawsze odpowiada HTTP 200, więc odmowę ładowarki wykrywa `fail_if`,
- `smart_charging_limit` jest pomijany (SKIP): API SteVe wymaga profilu ładowania utworzonego
  wcześniej w panelu WWW.

**Znaleziony błąd SteVe.** Na świeżej bazie, gdy kilkanaście nowych stacji rejestruje się
jednocześnie, MariaDB zgłasza deadlock przy zapisie złączy i SteVe odpowiada `InternalError`
na pierwszy `StatusNotification` (w naszych próbach ok. 2 na 3 uruchomienia). `fleet_bootstrap`
dostaje wtedy FAIL z osią czasu ładowarki. Przy kolejnym uruchomieniu (stacje już zarejestrowane)
cały zestaw przechodzi. To przykład błędu, który wychodzi dopiero przy równoczesnym podłączaniu
floty.

Mock zostaje domyślnym celem `demo`, `smoke` i testów w CI; SteVe ma osobny workflow
(`.github/workflows/steve.yml`, uruchamiany ręcznie i co tydzień).

Pełny opis – czym jest SteVe, jaką rolę pełni w projekcie, jak z nim pracować i jak czytać
wyniki: [docs/steve.md](docs/steve.md).

## Definicja testu

```yaml
name: "Release 5.4.0"

target:
  url: ${CPMS_URL:-ws://localhost:9000/ocpp}   # charge point id jest doklejane: .../ocpp/EVT-00001
  version: "5.4.0"
  commands:                                     # opcjonalnie: API CPMS do komend zdalnych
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
  - use: reconnect_storm            # scenariusz z biblioteki
    params: { percentage: 100% }
  - use: network_loss
    params: { percentage: 20%, outage: 30s }
  - name: my_custom_chaos           # własna oś czasu
    actions:
      - { at: 10s, action: disconnect, percentage: 30%, save_as: cut }
      - { at: 15s, action: latency, latency: 5s, where: online }
      - { at: 20s, action: packet_loss, loss: 40%, where: online }
      - { at: 60s, action: clear_network }
      - { at: 60s, action: expect, group: cut, expect: { online: 100% }, within: 60s }
      - { at: 90s, action: charging_start, percentage: 50%, where: idle }
```

Pełna referencja akcji, oczekiwań i progów oraz katalog wszystkich scenariuszy: [docs/scenarios.md](docs/scenarios.md).

## CI/CD

W repozytorium CPMS wystarczy jeden krok – akcja buduje evtest, uruchamia test, porównuje z ostatnim
przebiegiem na `main` i komentuje wynik w pull requeście:

```yaml
- uses: dbqm45/ev-testing@v0.1
  with:
    definition: evtest/smoke.yaml
    target-url: ws://localhost:8180/ocpp
    baseline-branch: main
```

Żeby testować środowisko (np. QA) bez zmian w repozytoriach CPMS, użyj workflow `evtest QA` tego
repozytorium ([.github/workflows/qa.yml](.github/workflows/qa.yml)).
GitLab, Jenkins i inne: obraz `ghcr.io/dbqm45/ev-testing` albo binarki z GitHub Release, plus
`evtest summary` (Markdown do komentarza). Wszystko w [docs/ci.md](docs/ci.md), przykłady
w [examples/ci/](examples/ci/).

Kody wyjścia: `0` PASS/WARN, `1` FAIL (lub regresja w `compare`), `2` błąd konfiguracji.

## Architektura

```
            evtest run / capacity / matrix / compare
                          │
                 ┌────────▼────────┐        ┌──────────────┐
                 │ Scenario Engine │───────▶│  Reports     │ console · HTML · JUnit · JSON · Markdown
                 │ (YAML, library) │        └──────────────┘
                 └───┬─────────┬───┘
                     │         │ metrics hub (global + per scenario) ──▶ Prometheus
              ┌──────▼───┐  ┌──▼──────────────┐
              │  Fleet   │  │ CPMS commands   │ HTTP → API CPMS (remote start, reset…)
              │ Manager  │  └─────────────────┘
              └────┬─────┘
       ┌───────────┼───────────┐
  ┌────▼────┐ ┌────▼────┐ ┌────▼────┐   Virtual chargers (adaptery OCPP 1.6J / 2.0.1,
  │ EVT-001 │ │ EVT-002 │ │ EVT-…   │   sesje, kolejka offline, awarie, firmware, bezpieczeństwo)
  └────┬────┘ └────┬────┘ └────┬────┘
  ┌────▼───────────▼───────────▼────┐
  │  Fault injection link (per charger): down · silent · latency · loss ·
  │  bandwidth · blackhole · DNS · TLS · TCP RST
  └────────────────┬────────────────┘
                   ▼
                 CPMS  (wasz system albo `evtest mock-cpms`)
```

Szczegóły: [docs/architecture.md](docs/architecture.md). Roadmapa (chaos CPMS, 100k ładowarek,
production replay, OCPP 2.1, OCPI, digital twin, AI): [docs/roadmap.md](docs/roadmap.md).

## Struktura repozytorium

```
cmd/evtest/            CLI
internal/charger/      wirtualna ładowarka + adaptery protokołu (proto16.go, proto201.go)
internal/fleet/        flota, profile, selekcja
internal/netfault/     wstrzykiwanie awarii sieci + proxy dla prawdziwych ładowarek
internal/scenario/     definicje testów, silnik, biblioteka scenariuszy (library/*.yaml)
internal/report/       wyniki, progi, konsola, HTML, JUnit, Markdown, porównania
internal/metrics/      histogramy, liczniki, Prometheus
internal/mockcpms/     referencyjny Central System z wstrzykiwalnymi błędami
internal/ocpp/         ramkowanie OCPP-J i wiadomości 1.6 (v16) oraz 2.0.1 (v201)
internal/pki/          testowe CA i certyfikaty dla profili bezpieczeństwa 2 i 3
examples/              smoke, release, chaos, capacity, matrix, szablony CI
tests/                 definicje uruchamiane przez workflowy tego repozytorium (QA)
scripts/               wersjonowanie i wydania (Conventional Commits, changelog)
```

## Rozwój

```bash
go test -race ./...          # unit + end-to-end (flota vs mock CPMS, kilka minut)
go test -short ./...         # bez testów end-to-end
```

### Wersje i wydania

Wersja (`evtest version`) jest podnoszona automatycznie po każdym scaleniu do `main` na podstawie tytułów PR
w formacie [Conventional Commits](https://www.conventionalcommits.org/pl/v1.0.0/) (`feat: …` → nowa
funkcja, `fix: …` → poprawka); workflow dodaje wpis do [CHANGELOG.md](CHANGELOG.md), taguje `vX.Y.Z`
i tworzy GitHub Release. Zasady: [RELEASING.md](RELEASING.md).

```bash
npm run hooks:install                          # raz na klon: sprawdzanie komunikatów commitów
npm run lint:commit -- "feat(charger): …"      # sprawdzenie tytułu PR
npm run release -- --dry-run                   # jaka byłaby następna wersja
```
