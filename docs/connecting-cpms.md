# Podłączanie CPMS do evtest

Ten dokument opisuje, jak testy łączą się z CPMS i jak podłączyć dowolny CPMS – także
customowe rozwiązanie organizacji, o którym na starcie niewiele wiadomo.

## Jak testy łączą się z CPMS

`evtest` **udaje fizyczne ładowarki**. Każda wirtualna ładowarka otwiera połączenie WebSocket do
CPMS dokładnie tak, jak prawdziwa stacja w terenie. CPMS nie wie, że to test, i nie wymaga żadnej
integracji ani zmian w kodzie. Wszystko, co dotyczy połączenia, jest w sekcji `target` pliku YAML.

```
evtest (wirtualne ładowarki)                       Twój CPMS
 EVT-00001 ─┐  1) OCPP 1.6 przez WebSocket          ┌─ endpoint OCPP
 EVT-00002 ─┼─────────────────────────────────────▶ │  (zawsze potrzebny)
 …          │                                       │
 evtest ────┴─────────────────────────────────────▶ └─ REST API
               2) HTTP do API CPMS (opcjonalnie)       (opcjonalne)
```

### Kanał 1: OCPP przez WebSocket (zawsze potrzebny)

- `target.url` to adres, pod który normalnie łączą się ładowarki. `{id}` w adresie jest zamieniane
  na ID ładowarki (`EVT-00001`…); bez `{id}` ID jest doklejane na końcu (`…/ocpp/EVT-00001`).
- Tym kanałem idzie cały ruch ładowarki: BootNotification, Heartbeat, StatusNotification,
  Authorize, Start/StopTransaction, MeterValues – i w drugą stronę komendy z CPMS
  (RemoteStart, Reset, SetChargingProfile…), na które wirtualne ładowarki odpowiadają.
- Na tym kanale działa też wstrzykiwanie awarii sieci (zerwania, opóźnienia, utrata pakietów).

### Kanał 2: HTTP do API CPMS (opcjonalny)

Ładowarka nie może sama wywołać operacji, które w rzeczywistości inicjuje CPMS (zdalny start,
reset, odblokowanie). Żeby je przetestować, `evtest` „klika” je przez API CPMS i sprawdza, czy
komenda dotarła do ładowarki i czy została wykonana. Służą do tego:

- `target.provision` – przygotowanie CPMS **przed** testem, np. założenie tagów RFID lub stacji,
- `target.commands` – komendy wywoływane w trakcie scenariuszy (`remote_start`, `remote_stop`,
  `reset`, `unlock`, `set_charging_profile`).

Bez tego kanału testy działają; scenariusze, które go wymagają (`requires:`), dostają **SKIP**.

## Przykład: SteVe

`npm run steve` robi wszystko jednym poleceniem: uruchamia SteVe (jeśli nie działa – inaczej
`docker compose up` nic nie zmienia) i odpala testy. Plik `examples/steve.yaml` łączy się z SteVe
tak:

```yaml
target:
  url: ws://localhost:8180/steve/websocket/CentralSystemService/{id}   # kanał OCPP
  provision:                                  # zakłada tagi RFID przez API SteVe
    - url: http://localhost:8180/steve/api/v1/ocppTags …
  commands:                                   # komendy zdalne przez API SteVe
    remote_start: { url: http://localhost:8180/steve/api/v1/operations/RemoteStartTransaction, … }
```

Szczegóły: [steve.md](steve.md).

## Co trzeba ustalić o swoim CPMS

Przy customowym CPMS najpierw zbierz odpowiedzi na te pytania (np. od zespołu, który go
utrzymuje). Kolumna „Bez tego” mówi, co się stanie, jeśli odpowiedzi nie ma.

| # | Pytanie | Gdzie w YAML | Bez tego |
|---|---|---|---|
| 1 | Jaki jest adres endpointu OCPP dla ładowarek (np. `wss://cpms-staging.firma.pl/ocpp/{id}`) i czy jest środowisko testowe/staging? | `target.url` | nie da się testować |
| 2 | Którą wersję OCPP obsługuje? `evtest` obsługuje dziś **OCPP 1.6J** (2.0.1 jest na roadmapie). | `target.protocol` | przy samym 2.0.1 – na razie nie przetestujesz |
| 3 | Czy CPMS przyjmuje nieznane ładowarki, czy trzeba je wcześniej zarejestrować? Jaki format ID akceptuje? | `fleet.id_prefix`, `target.provision` | ładowarki zostaną odrzucone (`boot_rejected` / błąd połączenia) |
| 4 | Jak uwierzytelnia ładowarki? (brak, Basic Auth – security profile 1, TLS – profile 2, certyfikaty klienta – profile 3) | `target.headers`, `wss://` | połączenia odrzucone (HTTP 401/403) |
| 5 | Jak autoryzuje tagi RFID? Czy są tagi testowe albo API do ich zakładania? | `fleet.id_tags`, `target.provision` | sesje odrzucane (`authorize_rejected`) |
| 6 | Czy ma API do komend zdalnych (start/stop, reset, unlock, profile ładowania)? Jak się do niego uwierzytelnić? | `target.commands` | scenariusze Remote Control / Smart Charging dostaną SKIP |
| 7 | Czy API zwraca błąd HTTP, gdy ładowarka odmówi, czy 200 z odmową w treści? | `fail_if` | odmowy mogą przejść niezauważone |
| 8 | Ile ładowarek wolno podłączyć do środowiska testowego? Czy są limity połączeń / rate limiting? | `fleet.chargers`, `ramp_up` | ryzyko przeciążenia wspólnego środowiska |
| 9 | Czy środowisko jest osiągalne z miejsca uruchamiania testów (VPN, firewall, allowlista IP)? | – | `connect_failed` dla wszystkich ładowarek |

## Podłączanie krok po kroku

### 1. Zacznij od minimum – sam kanał OCPP

Najmniejsza działająca konfiguracja – bez API, bez komend zdalnych:

```yaml
# my-cpms.yaml
name: "Mój CPMS – smoke"

target:
  url: wss://cpms-staging.firma.pl/ocpp/{id}
  version: "staging"                 # wersja CPMS widoczna w raportach i w compare

fleet:
  chargers: 5                        # zacznij od małej floty
  id_prefix: "EVTEST-"              # ID muszą być akceptowane przez CPMS (pytanie 3)
  id_tags: [TEST-TAG-1]              # tag, który CPMS zna (pytanie 5)

suites: [smoke]
```

```bash
./run.sh evtest validate -f my-cpms.yaml
./run.sh evtest run -f my-cpms.yaml
```

Jeśli `fleet_bootstrap` przechodzi, ładowarki łączą się i są akceptowane – połączenie działa.

### 2. Uwierzytelnianie ładowarek (jeśli wymagane)

```yaml
target:
  url: wss://cpms-staging.firma.pl/ocpp/{id}     # wss:// = TLS (security profile 2)
  headers:
    Authorization: "Basic ${CPMS_CP_AUTH}"       # base64("id:hasło") – security profile 1
```

Ograniczenie: nagłówki są **wspólne dla całej floty**, więc wszystkie wirtualne ładowarki muszą
mieć to samo hasło. Hasła per ładowarka i certyfikaty klienta (profile 3) nie są jeszcze
obsługiwane.

### 3. Rejestracja stacji i tagów (jeśli CPMS tego wymaga)

Jeśli CPMS ma API, użyj `target.provision` – wykona się przed połączeniem floty:

```yaml
target:
  provision:
    - name: register stations
      for_each: charger
      method: POST
      url: https://cpms-staging.firma.pl/api/stations
      headers: { Authorization: "Bearer ${CPMS_TOKEN}" }
      body: '{"id":"{{.ChargerID}}"}'
      expect_status: [201, 409]          # 409 = już istnieje – kolejne uruchomienia też przejdą
    - name: register RFID tags
      for_each: charger
      method: POST
      url: https://cpms-staging.firma.pl/api/tags
      headers: { Authorization: "Bearer ${CPMS_TOKEN}" }
      body: '{"idTag":"{{.ChargerTag}}"}'
      expect_status: [201, 409]
```

Bez API: zarejestruj stacje i tagi ręcznie w CPMS i podaj je w `fleet.id_prefix` / `fleet.id_tags`.

### 4. Komendy zdalne (jeśli CPMS ma API)

```yaml
target:
  commands:
    remote_start:
      method: POST
      url: https://cpms-staging.firma.pl/api/stations/{{.ChargerID}}/start
      headers: { Authorization: "Bearer ${CPMS_TOKEN}" }
      body: '{"connectorId":{{.ConnectorID}},"idTag":"{{.ChargerTag}}"}'
      fail_if: ['"Rejected"']           # gdy API zwraca 200 także przy odmowie ładowarki
    remote_stop:
      method: POST
      url: https://cpms-staging.firma.pl/api/transactions/{{.TransactionID}}/stop
      headers: { Authorization: "Bearer ${CPMS_TOKEN}" }
```

Dostępne nazwy komend i scenariusze, które ich używają:

| Komenda | Scenariusz |
|---|---|
| `remote_start`, `remote_stop` | `remote_start_stop` |
| `reset` | `remote_reset` |
| `unlock` | `unlock_connector` |
| `set_charging_profile` | `smart_charging_limit` |

Zmienne w szablonach: `.ChargerID`, `.ChargerTag`, `.IDTag`, `.ConnectorID`, `.TransactionID`
(aktywna transakcja ładowarki – ID nadane przez CPMS), `.Vars.<nazwa>`.

### 5. Rozbuduj zestaw i progi

Gdy smoke przechodzi, dołóż zestawy i scenariusze oraz progi jakości:

```yaml
suites: [conformance-ocpp16]
scenarios:
  - use: network_loss
  - use: reconnect_storm
  - use: simultaneous_sessions
thresholds:
  max_error_rate: 0.5%
  max_latency_p95: 1s
  max_reconnect_time: 45s
```

Lista scenariuszy: `./run.sh evtest scenarios`. Pełna referencja pól: [scenarios.md](scenarios.md).
Najpełniejszy działający przykład: `examples/steve.yaml`.

## Uruchamianie z Dockerem (bez Go) – na co uważać

Bez zainstalowanego Go `./run.sh evtest …` uruchamia `evtest` w kontenerze Dockera:

- **`localhost` w kontenerze to kontener, nie Twój komputer.** CPMS działający lokalnie adresuj
  jako `host.docker.internal:PORT` (Docker Desktop na macOS/Windows). Zdalny CPMS
  (`wss://cpms-staging…`) działa bez zmian.
- **Zmienne środowiskowe nie są przekazywane do kontenera.** `${CPMS_TOKEN}` i podobne w YAML
  zostaną puste – na razie wpisuj wartości bezpośrednio w pliku (nie commituj sekretów!) albo
  zainstaluj Go, wtedy `evtest` działa bezpośrednio na hoście i widzi zmienne środowiskowe.
- Plik YAML musi leżeć w katalogu repozytorium (jest montowany do kontenera jako `/work`).

`npm run steve` tych ograniczeń nie ma – sam ustawia sieć i adresy.

## Dobre praktyki

- **Testuj środowisko testowe/staging, nie produkcję.** Scenariusze celowo powodują awarie,
  resety i setki jednoczesnych sesji, a transakcje testowe trafiają do bazy CPMS.
- **Zaczynaj od małej floty** (`--chargers 5`) i zwiększaj, gdy podstawy przechodzą.
- **Uzgodnij testy z zespołem CPMS** – zwłaszcza obciążeniowe (`capacity`) i chaos na wspólnym
  środowisku.
- **Używaj osobnego prefiksu ID** (`fleet.id_prefix`), żeby dane testowe dało się łatwo
  odróżnić i posprzątać.
- **Porównuj wydania:** uruchom ten sam plik na dwóch wersjach CPMS z `--target-version` i użyj
  `evtest compare` (test różnicowy).

## Diagnostyka

| Objaw w raporcie | Prawdopodobna przyczyna |
|---|---|
| `connect_failed` u wszystkich ładowarek | zły `target.url`, brak dostępu sieciowego, CPMS nie działa |
| `connect_failed: HTTP 401/403` | uwierzytelnianie ładowarek (pytanie 4) |
| `connect_failed: HTTP 404` | zła ścieżka endpointu OCPP |
| `subprotocol_mismatch` | CPMS nie negocjuje `ocpp1.6` (np. obsługuje tylko 2.0.1) |
| `boot_rejected` / `boot_pending` | CPMS nie zna stacji – rejestracja (pytanie 3) |
| `authorize_rejected` | nieznany tag RFID (pytanie 5) |
| `cpms_command:…:failed` | błąd API CPMS – szczegóły w komunikacie checka |
| SKIP scenariuszy Remote Control | brak `target.commands` dla tych komend |

Każda ładowarka ma oś czasu zdarzeń w raporcie (`report.html`) przy niezaliczonych sprawdzeniach,
a `--trace plik.jsonl` zapisuje każdą ramkę OCPP – to najszybszy sposób, żeby zobaczyć, co
dokładnie odpowiedział CPMS.
