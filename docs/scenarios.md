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

`evtest scenarios` wypisuje aktualną listę z parametrami. Scenariusz z biblioteki dołączasz przez
`- use: <nazwa>` (z `params:`) albo całym zestawem (`suites: [...]`).

### Zestawy

- `smoke` – szybki test PR (heartbeat, sesja, zły RFID, nieznana akcja)
- `mvp` – 15 scenariuszy MVP
- `conformance-ocpp16`, `conformance-ocpp201` – Core, Remote Control, Smart Charging, Error Handling,
  aktualizacja firmware i odrzucanie złych haseł; `conformance-ocpp201` dodatkowo raport modelu
  urządzenia (wersję wybiera `target.protocol`)
- `connectivity`, `chaos`, `hardware`, `load`
- `security` – Basic auth i rotacja haseł ([security.md](security.md))
- `firmware` – aktualizacje firmware z awariami ([firmware.md](firmware.md))

Scenariusze wymagające komend CPMS (`requires`) albo konkretnego profilu bezpieczeństwa lub wersji
OCPP są w zestawie pomijane (`SKIP`), gdy warunek nie jest spełniony – zestaw można więc uruchomić
na każdym CPMS.

### Katalog

| Scenariusz | ID | Co sprawdza | Parametry | Wymaga |
|---|---|---|---|---|
| **Core** | | | | |
| `boot_notification` | CORE-001 | ładowarki po restarcie wysyłają BootNotification i są przyjmowane | `percentage`, `within` | – |
| `heartbeat` | CORE-002 | CPMS odpowiada na Heartbeat | `within` | – |
| `status_notification` | CORE-003 | ładowarki ponownie wysyłają statusy wszystkich złączy, CPMS przyjmuje każdy | – | – |
| `authorize_invalid` | CORE-004 | nieznany RFID jest odrzucany, transakcja nie startuje | `percentage`, `id_tag` | – |
| `charging_session` | CORE-010 | pełna sesja: autoryzacja, start, pomiary, stop | `percentage`, `session` | – |
| `meter_values` | CORE-011 | okresowe pomiary (energia, moc, SoC) są przyjmowane | `percentage`, `within` | – |
| `ev_suspend_resume` | CORE-012 | pauza po stronie auta (SuspendedEV) i wznowienie | `percentage` | – |
| **Remote Control** | | | | |
| `remote_start_stop` | RC-001 | zdalny start i stop sesji | `percentage`, `stop_after` | `remote_start`, `remote_stop` |
| `remote_reset` | RC-002 | zdalny reset, ładowarki wracają | `percentage` | `reset` |
| `unlock_connector` | RC-003 | zdalne odblokowanie złącza | `percentage` | `unlock` |
| **Smart Charging** | | | | |
| `smart_charging_limit` | SC-001 | limit mocy w trakcie sesji | `percentage` | `set_charging_profile` |
| **Device Model** | | | | |
| `base_report` | DM-001 | CPMS pobiera model urządzenia (GetBaseReport → NotifyReport) | `percentage` | `base_report`, OCPP 2.0.1 |
| **Security** | | | | |
| `basic_auth_rejected` | SEC-001 | złe hasło → HTTP 401, ładowarki offline; z dobrym hasłem wracają | `percentage`, `duration` | profil 1 lub 2 |
| `password_rotation` | SEC-002 | CPMS zmienia hasło, ładowarki łączą się z nowym (zmienia hasło w CPMS!) | `percentage` | `set_password`, profil 1 lub 2 |
| **Firmware** | | | | |
| `firmware_update` | FW-001 | pobranie, instalacja, restart, `Installed` z nową wersją | `percentage`, `within` | `update_firmware` |
| `firmware_install_failure` | FW-002 | nieudana instalacja jest zgłaszana, ładowarki działają dalej | `percentage`, `within` | `update_firmware` |
| `firmware_bricked` | FW-003 | część rolloutu nie wraca; CPMS przyjmuje je po odzyskaniu | `percentage`, `outage` | `update_firmware` |
| `firmware_update_during_charging` | FW-004 | instalacja czeka na koniec sesji | `percentage`, `session` | `update_firmware` |
| **Error Handling** | | | | |
| `unknown_action` | ERR-001 | nieznana akcja → CALLERROR `NotImplemented` | – | – |
| `invalid_payload` | ERR-002 | pole złego typu → CALLERROR | – | – |
| `missing_required_fields` | ERR-003 | brak wymaganych pól → CALLERROR | – | – |
| `malformed_frame` | ERR-004 | uszkodzona ramka JSON nie zrywa połączenia | `percentage` | – |
| **Connectivity** | | | | |
| `network_loss` | NET-001 | część floty traci sieć w trakcie ładowania; sesje trwają offline, po powrocie kolejka jest dostarczona | `percentage`, `outage`, `mode`, `recovery` | – |
| `silent_network_loss` | NET-002 | half-open TCP: CPMS nie wie, że ładowarka zniknęła | `percentage`, `outage`, `recovery` | – |
| `reconnect_storm` | NET-003 | cała flota traci sieć i wraca w tej samej chwili (np. awaria ISP lub VPN) | `percentage`, `outage`, `recovery` | – |
| `flapping_connection` | NET-004 | połączenie znika i wraca cyklicznie | `percentage`, `interval`, `duration`, `recovery` | – |
| `high_latency` | NET-005 | sesje przy dużym opóźnieniu sieci | `percentage`, `latency`, `jitter`, `duration` | – |
| `packet_loss` | NET-006 | utrata pakietów (retransmisje) | `percentage`, `loss`, `duration` | – |
| `dns_failure` | NET-007 | błąd DNS, powrót po naprawie | `percentage`, `duration`, `recovery` | – |
| `tls_failure` | NET-008 | błąd TLS przy łączeniu, powrót po naprawie | `percentage`, `duration`, `recovery` | – |
| `blackhole` | NET-009 | ruch zatrzymany bez zamykania połączeń | `percentage`, `duration`, `recovery` | – |
| **Hardware Faults** | | | | |
| `hardware_fault` | HW-001 | awaria w trakcie ładowania: Faulted z kodem, koniec transakcji, powrót | `percentage`, `fault`, `fault_duration` | – |
| `emergency_stop` | HW-002 | wyłącznik awaryjny przerywa sesje | `percentage` | – |
| `reboot_during_charging` | HW-003 | restart w trakcie sesji; przerwane transakcje zgłaszane po restarcie | `percentage` | – |
| **Performance** | | | | |
| `simultaneous_sessions` | LOAD-001 | każda wolna ładowarka zaczyna sesję w tej samej sekundzie; czas startu i skuteczność | `percentage`, `session`, `max_start_p95`, `min_success` | – |
| `boot_storm` | LOAD-002 | cała flota restartuje się naraz (np. po awarii zasilania lokalizacji) | `percentage`, `recovery` | – |
| **Chaos** | | | | |
| `fleet_chaos` | CHAOS-001 | chaos etapami: 10%, potem 20% floty traci sieć, fala reconnectów, 30% zaczyna ładować w trakcie powrotu | `recovery`, `cpms_restart` | – |
| `cpms_restart` | CHAOS-002 | restart CPMS Twoją komendą (np. `kubectl rollout restart`) w trakcie ładowania, flota wraca | `command`, `recovery` | – |

### Komendy CPMS używane przez scenariusze

Scenariusze z kolumny „Wymaga” wywołują `target.commands.<nazwa>` – adres i treść żądania zależą od
API Twojego CPMS. Przykład dla mock CPMS:

```yaml
target:
  commands:
    remote_start:         { url: "http://cpms/api/chargers/{{.ChargerID}}/remote-start", body: '{"idTag":"{{.IDTag}}"}' }
    remote_stop:          { url: "http://cpms/api/chargers/{{.ChargerID}}/remote-stop", body: '{"transactionId":"{{.TransactionID}}"}' }
    reset:                { url: "http://cpms/api/chargers/{{.ChargerID}}/reset", body: '{"type":"Soft"}' }
    unlock:               { url: "http://cpms/api/chargers/{{.ChargerID}}/unlock", body: '{"connectorId":{{.ConnectorID}}}' }
    set_charging_profile: { url: "http://cpms/api/chargers/{{.ChargerID}}/charging-profile", body: '{"connectorId":{{.ConnectorID}},"limitW":7400}' }
    base_report:          { url: "http://cpms/api/chargers/{{.ChargerID}}/report", body: '{"type":"FullInventory"}' }   # GetBaseReport (2.0.1)
    update_firmware:      { url: "http://cpms/api/chargers/{{.ChargerID}}/firmware", body: '{"version":"2.2.0"}' }      # UpdateFirmware
    set_password:         { method: POST, url: "http://cpms/api/chargers/{{.ChargerID}}/password" }                 # nowe hasło Basic auth
```

Szczegóły nowych obszarów: model urządzenia – [protocols.md](protocols.md#model-urządzenia-device-model-ocpp-201),
bezpieczeństwo – [security.md](security.md), firmware – [firmware.md](firmware.md).
