# Referencja definicji testów

Definicja testu to plik YAML. Nieznane pola są błędem (literówka nie wyłączy po cichu testu).
`${VAR}` i `${VAR:-domyślna}` są podmieniane ze zmiennych środowiskowych.

## Sekcje główne

| Pole | Opis |
|---|---|
| `name`, `description`, `labels` | opis przebiegu (labels trafiają do `result.json`) |
| `target.url` | endpoint OCPP; ID ładowarki jest doklejane (`…/ocpp/EVT-00001`) lub wstawiane w miejsce `{id}` |
| `target.protocol` | `ocpp1.6` (domyślnie), `ocpp2.0.1` albo `auto` (ładowarka oferuje obie wersje, wybiera CPMS); szczegóły w [protocols.md](protocols.md) |
| `target.version` | wersja CPMS widoczna w raportach i w `compare` |
| `target.headers` | nagłówki handshake WebSocket |
| `target.security` | Security Profile 1–3: hasło per ładowarka, `ca_file`, certyfikaty klienta ([security.md](security.md)) |
| `target.commands` | szablony HTTP do API CPMS używane przez `cpms_command` |
| `fleet` | rozmiar i skład floty (niżej) |
| `settings` | `startup_timeout` (60s), `startup_online` (100%), `settle` (3s), `isolation` (true), `recovery_timeout` (90s), `seed` |
| `thresholds` | progi dla całego przebiegu; scenariusz może je nadpisać |
| `suites` | dołącza wszystkie scenariusze biblioteki z danym tagiem |
| `scenarios` / `tests` | lista scenariuszy (z biblioteki `use:` albo własnych) |
| `matrix` | cele i modele dla `evtest matrix` |

### Flota

```yaml
fleet:
  chargers: 1000
  id_prefix: "EVT-"            # EVT-00001 …
  id_tags: [TAG-A, TAG-B]      # tagi RFID (domyślnie EVTEST-00001 …)
  ramp_up: 30s                 # rozłożenie połączeń w czasie
  defaults:                    # nadpisania dla wszystkich profili
    meter_interval: 15s
    ping_interval: 30s         # WebSocket ping; martwe połączenie wykrywane po 2×ping+5s
    call_timeout: 15s
    reconnect_min: 1s
    reconnect_max: 30s
  models:
    - profile: generic-ac-22   # generic-ac-11 | generic-ac-22 | generic-dc-50 | generic-dc-150
      weight: 70
      vendor: ABB              # dowolne pola profilu nadpisują wbudowany profil
      model: Terra AC
      firmware: 1.8.21
      protocol: ocpp2.0.1      # opcjonalnie: wersja OCPP tego modelu (flota mieszana)
```

Pola profilu: `name vendor model firmware protocol firmware_download_time firmware_install_time connectors max_power_w phases voltage ev_battery_wh
meter_interval ping_interval call_timeout reconnect_min reconnect_max boot_delay
authorize_remote_tx local_authorize_offline offline_queue_size`.

### Komendy CPMS

```yaml
target:
  commands:
    remote_start:
      method: POST                       # domyślnie POST gdy jest body, inaczej GET
      url: "https://cpms/api/chargers/{{.ChargerID}}/start"
      body: '{"connector":{{.ConnectorID}},"idTag":"{{.ChargerTag}}"}'
      basic_auth: "admin:${CPMS_PASSWORD}"   # albo headers: { Authorization: "Bearer ${CPMS_TOKEN}" }
      expect_status: [200, 202]          # domyślnie 2xx
      fail_if: ['"response":"Rejected"'] # porażka, gdy odpowiedź zawiera któryś z tekstów
      timeout: 20s
```

Zmienne szablonu: `.ChargerID`, `.ChargerTag` (tag RFID ładowarki z `fleet.id_tags`), `.IDTag`
(z akcji, domyślnie `REMOTE-<id>`), `.ConnectorID`, `.TransactionID` (aktywna transakcja
ładowarki; w OCPP 2.0.1 to tekst – w JSON weź ją w cudzysłów), `.Vars.<nazwa>` (z `vars:` akcji). Odpowiedź zawierająca `"status":"Rejected"` jest
zawsze błędem; `fail_if` dodaje własne wzorce – potrzebne, gdy CPMS zwraca HTTP 200 także przy
odmowie ładowarki (np. SteVe).
Scenariusze biblioteki deklarują `requires:`; bez odpowiednich komend są pomijane (`SKIP`).
Scenariusz z `protocols: [ocpp2.0.1]` jest pomijany, gdy żadna ładowarka floty nie rozmawia tą wersją.
Komenda `base_report` (scenariusz `base_report`) powinna wywołać w CPMS `GetBaseReport` dla ładowarki.

### Przygotowanie CPMS (`provision`)

Żądania wykonywane raz przed połączeniem floty – np. rejestracja tagów RFID albo stacji:

```yaml
target:
  provision:
    - name: register RFID tags
      for_each: charger          # albo pominięte = jedno żądanie
      url: http://cpms/api/tags
      basic_auth: admin:secret
      body: '{"idTag":"{{.ChargerTag}}"}'
      expect_status: [201, 409]  # 409 = już istnieje
      concurrency: 20
```

Wynik każdego kroku jest sprawdzeniem w scenariuszu `fleet_bootstrap`. Kompletny przykład
(prawdziwy CPMS SteVe): `examples/steve.yaml`, opis w [steve.md](steve.md).

## Scenariusz

```yaml
- name: my_scenario
  id: CUSTOM-001
  category: Connectivity       # grupuje wynik w raporcie (scoring per kategoria)
  description: ...
  duration: 2m                 # opcjonalnie; domyślnie koniec po wykonaniu wszystkich akcji + settle
  isolation: true              # po scenariuszu: czyszczenie awarii, zatrzymanie sesji, test powrotu floty
  thresholds: { max_reconnect_time: 20s }
  requires: [remote_start]     # potrzebne target.commands; bez nich SKIP
  security_profiles: [1, 2]    # tylko dla tych profili target.security; inaczej SKIP
  protocols: [ocpp2.0.1]       # tylko dla tych wersji OCPP; bez takich ładowarek SKIP
  actions: [...]
```

Scenariusz z biblioteki: `- use: network_loss` + `params:`; pola podane obok `use` nadpisują
scenariusz (`name`, `thresholds`, `duration`…), a `actions` są dopisywane.

## Akcje

Wspólne pola: `at` (offset od startu scenariusza), `name`, selektor ładowarek, `save_as`,
`spread` (rozłożenie akcji na wybrane ładowarki w oknie czasu), `duration` (efekt jest cofany po
tym czasie; dla `charging_start` – długość sesji).

**Selektor**: `percentage: 30%` | `count: 100` | `chargers: [EVT-00001]`, opcjonalnie
`model: generic-dc-150`, `protocol: ocpp1.6|ocpp2.0.1` (wersja wynegocjowana), `where: online|offline|charging|idle|faulted`, `group: <save_as>`.
Brak selektora = cała flota. Wybór jest losowy, ale powtarzalny dla tego samego `settings.seed`.

### Sieć

| Akcja | Parametry | Efekt |
|---|---|---|
| `disconnect` | `mode: close\|silent` | brak uplinku. `close`: połączenia zamknięte; `silent`: half-open TCP – CPMS nie wie, że ładowarka zniknęła, dopóki nie wyśle danych po powrocie sieci |
| `reconnect` | | przywraca uplink (zdejmuje down/blackhole) |
| `clear_network` | | usuwa wszystkie awarie sieci |
| `latency` | `latency`, `jitter` | opóźnienie RTT |
| `packet_loss` | `loss: 20%` | utrata pakietów modelowana jako retransmisje TCP (200ms, 400ms…) |
| `bandwidth` | `bandwidth_kbps` | limit przepustowości |
| `blackhole` | | ruch zatrzymany (firewall drop) bez zamykania połączeń |
| `dns_failure` / `tls_failure` | | nowe połączenia kończą się błędem DNS / TLS |
| `tcp_reset` | | natychmiastowy RST otwartych połączeń |
| `flap` | `duration`, `interval`, `mode` | połączenie znika i wraca co `interval` |

### Ładowarka

| Akcja | Parametry | Efekt |
|---|---|---|
| `charging_start` | `id_tag`, `connector`, `duration`, `start_soc` | podłączenie EV + RFID: Authorize → start transakcji → pomiary (1.6: StartTransaction/MeterValues, 2.0.1: TransactionEvent) |
| `charging_stop` | `connector` | kierowca kończy sesję |
| `ev_suspend` / `ev_resume` | | `SuspendedEV` |
| `fault` | `fault`, `connector` | awaria sprzętowa → `Faulted` z kodem OCPP, przerwanie transakcji |
| `clear_fault` | | usunięcie awarii |
| `reboot` | `mode: hard\|soft` | restart (soft najpierw kończy transakcje) |
| `send` | `message: Heartbeat\|StatusNotification\|BootNotification\|DataTransfer` | wysłanie wiadomości teraz |
| `probe` | `kind: unknown_action\|invalid_payload\|missing_fields\|invalid_json` | test obsługi błędów CPMS |
| `set_password` | `password`, `duration` | ładowarka łączy się z innym hasłem Basic auth (po `duration` wraca stare) |
| `firmware_fault` / `clear_firmware_fault` | `fault: download_failed\|invalid_signature\|install_failed\|bricked`, `duration` | następne aktualizacje firmware się nie udają ([firmware.md](firmware.md)) |
| `select` | | tylko zapamiętuje wybór (`save_as`) |

### CPMS i środowisko

| Akcja | Parametry | Efekt |
|---|---|---|
| `cpms_command` | `command`, `vars`, `concurrency` | wywołanie `target.commands.<command>` dla każdej wybranej ładowarki |
| `http` | `http: {method,url,body,headers}` | pojedyncze żądanie (lub per ładowarka, gdy podano selektor) |
| `exec` | `run`, `within` (timeout) | komenda powłoki, np. `kubectl rollout restart …` (chaos po stronie CPMS) |
| `log` | `message` | wpis w logu scenariusza |

### Oczekiwania (`action: expect`)

```yaml
- at: 30s
  action: expect
  group: cut
  expect: { online: 100% }      # dokładnie jedno z poniższych
  within: 60s                   # sprawdzane co 200 ms do skutku
  severity: warn                # opcjonalnie: porażka = WARN zamiast FAIL
```

| Warunek | Znaczenie |
|---|---|
| `online: X%` / `offline: X%` | udział wybranych ładowarek połączonych i zaakceptowanych przez CPMS |
| `status: Charging` + `ratio` | udział ładowarek z co najmniej jednym złączem w danym statusie |
| `event: <wzorzec>` + `ratio` | udział ładowarek, które zarejestrowały zdarzenie (od startu scenariusza lub `since: action`) |
| `no_event: <wzorzec>` | żadna ładowarka nie zarejestrowała zdarzenia przez całe okno |
| `max_queue: N` | niedostarczonych wiadomości transakcyjnych ≤ N |

Wzorce zdarzeń obsługują `*`. Najważniejsze zdarzenia: `connected`, `connect_failed`,
`disconnected`, `reconnected`, `subprotocol_mismatch`, `boot_accepted|pending|rejected`, `heartbeat_ok`,
`authorize_accepted|rejected|offline`, `tx_started`, `tx_started_offline`, `tx_confirmed`,
`tx_rejected`, `tx_start_failed`, `tx_stopped`, `meter_values_ok`, `queued:<Action>`,
`queue_flushed`, `status:<Status>`, `received:<Action>` (nazwa wiadomości na drucie),
`command:remote_start|remote_stop|reset|unlock|charging_profile|clear_charging_profile|availability|trigger|configuration|get_report`
(komenda CPMS niezależnie od wersji OCPP), `call_error:<Action>:<Code>`,
`timeout:<Action>`, `fault:<kind>`, `fault_cleared`, `charging_profile_applied`, `reboot`,
`report_sent`, `report_failed` (raport modelu urządzenia 2.0.1), `auth_rejected`, `tls_failed`,
`password_changed`, `password_set`, `security_event:<typ>`, `command:update_firmware`,
`firmware:<Status>`, `firmware_downloaded`, `firmware_install_waiting`, `firmware_updated`,
`firmware_failed`, `firmware_bricked`,
`probe:<kind>:<wynik>`, `cpms_command:<name>:ok|failed`, `action:<akcja>`.

## Progi

```yaml
thresholds:
  max_error_rate: 0.1%            # (CALLERROR + timeout) / odpowiedziane wywołania
  max_timeouts: 0
  max_latency_p95: 500ms          # latencja odpowiedzi CPMS na wywołania ładowarek
  max_latency_p99: 2s
  max_reconnect_time: 30s         # od utraty połączenia do ponownego BootNotification Accepted
  max_session_start_p95: 3s       # od podłączenia do zaakceptowanego startu transakcji
  min_session_success_rate: 99.9% # sesje odrzucone celowo (zły RFID) się nie liczą
  actions:
    StartTransaction: { max_latency_p95: 300ms, max_error_rate: 0% }
    TransactionEvent: { max_latency_p95: 300ms }   # OCPP 2.0.1
```

Progi bez danych (np. brak reconnectów) są pomijane. Wywołania utracone przez zerwane połączenie
nie są liczone jako błędy CPMS.

## Biblioteka

`evtest scenarios` wypisuje aktualną listę z parametrami. Zestawy:

- `smoke` – szybki test PR (heartbeat, sesja, zły RFID, nieznana akcja)
- `mvp` – 15 scenariuszy MVP
- `conformance-ocpp16`, `conformance-ocpp201` – Core, Remote Control, Smart Charging, Error Handling
  (te same scenariusze; wersję wybiera `target.protocol`)
- `connectivity`, `chaos`, `hardware`, `load`
- `security` – Basic auth i rotacja haseł ([security.md](security.md))
- `firmware` – aktualizacje firmware z awariami ([firmware.md](firmware.md))
