# Podłączanie CPMS do evtest

Ten dokument opisuje, jak testy łączą się z CPMS i jak podłączyć dowolny CPMS – także
customowe rozwiązanie organizacji, o którym na starcie niewiele wiadomo.

> Chcesz po prostu sprawdzić, czy evtest połączy się z Waszym środowiskiem testowym? Gotowa
> instrukcja krok po kroku z 10 ładowarkami: [first-run.md](first-run.md).

## Szybka ścieżka

### 1. Sprawdź, że wszystko działa – na mocku

Mock CPMS działa na Twoim komputerze, a `evtest` łączy się z nim tak, jak połączy się z Twoim
CPMS. Dwa terminale w katalogu repozytorium:

```bash
# terminal 1 – mock CPMS (zostaw uruchomiony, Ctrl+C go zatrzymuje)
npm run mock

# terminal 2 – testy
CPMS_URL=ws://localhost:9000/ocpp npm run evtest -- run -f examples/smoke.yaml
```

Oczekiwany wynik: informacja `note: … localhost URL(s) now point to host.docker.internal`
(przy uruchomieniu przez Dockera), 5 scenariuszy PASS w ok. minutę i raport w
`evtest-report/report.html`. W trakcie testu podłączone ładowarki widać na
http://localhost:9000/api/chargers.

### 2. Podłącz własny CPMS

1. **Zbierz informacje o CPMS** – odpowiedzi na pytania z sekcji
   [Co trzeba ustalić o swoim CPMS](#co-trzeba-ustalić-o-swoim-cpms) (endpoint OCPP, wersja OCPP,
   rejestracja stacji, uwierzytelnianie, tagi RFID, API).
2. **Utwórz `my-cpms.yaml`** z [minimalnej konfiguracji](#1-zacznij-od-minimum--sam-kanał-ocpp)
   (sam kanał OCPP, mała flota, zestaw `smoke`).
3. **Uruchom test:**
   ```bash
   CPMS_URL=wss://cpms-staging.twoja-firma/ocpp/{id} npm run evtest -- run -f my-cpms.yaml --chargers 5
   ```
4. **Rozbudowuj, gdy `fleet_bootstrap` przechodzi:** tagi RFID, komendy zdalne przez API, zestaw
   `conformance-ocpp16`, scenariusze chaosu i progi (kroki 2–5 poniżej).

> Testuj środowisko testowe/staging, nie produkcję – scenariusze celowo wywołują awarie i setki
> sesji.

## Jak testy łączą się z CPMS

`evtest` **udaje fizyczne ładowarki**. Każda wirtualna ładowarka otwiera połączenie WebSocket do
CPMS dokładnie tak, jak prawdziwa stacja w terenie. CPMS nie wie, że to test, i nie wymaga żadnej
integracji ani zmian w kodzie. Wszystko, co dotyczy połączenia, jest w sekcji `target` pliku YAML.

```
evtest (wirtualne ładowarki)                       Twój CPMS
 EVT-00001 ─┐  1) OCPP 1.6/2.0.1 przez WebSocket    ┌─ endpoint OCPP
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
| 2 | Którą wersję OCPP obsługuje? `evtest` obsługuje **OCPP 1.6J i 2.0.1**; nie wiesz – ustaw `auto` i sprawdź w raporcie, co wybrał CPMS ([protocols.md](protocols.md)). | `target.protocol` (albo `protocol` per model) | CPMS obsługuje inną wersję (np. 2.1) – zdarzenie `subprotocol_mismatch` |
| 3 | Czy CPMS przyjmuje nieznane ładowarki, czy trzeba je wcześniej zarejestrować? Jaki format ID akceptuje? | `fleet.id_prefix`, `target.provision` | ładowarki zostaną odrzucone (`boot_rejected` / błąd połączenia) |
| 4 | Jak uwierzytelnia ładowarki? (brak, Basic Auth – security profile 1, TLS – profile 2, certyfikaty klienta – profile 3) | `target.security` ([security.md](security.md)) | połączenia odrzucone (HTTP 401/403, zdarzenia `auth_rejected` / `tls_failed`) |
| 5 | Jak autoryzuje tagi RFID? Czy są tagi testowe albo API do ich zakładania? | `fleet.id_tags`, `target.provision` | sesje odrzucane (`authorize_rejected`) |
| 6 | Czy ma API do komend zdalnych (start/stop, reset, unlock, profile ładowania)? Jak się do niego uwierzytelnić? | `target.commands` | scenariusze Remote Control / Smart Charging dostaną SKIP |
| 7 | Czy API zwraca błąd HTTP, gdy ładowarka odmówi, czy 200 z odmową w treści? | `fail_if` | odmowy mogą przejść niezauważone |
| 8 | Ile ładowarek wolno podłączyć do środowiska testowego? Czy są limity połączeń / rate limiting? | `fleet.chargers`, `ramp_up` | ryzyko przeciążenia wspólnego środowiska |
| 9 | Czy środowisko jest osiągalne z miejsca uruchamiania testów (VPN, firewall, allowlista IP)? | – | `connect_failed` dla wszystkich ładowarek |

## Podłączanie krok po kroku

### 1. Zacznij od minimum – sam kanał OCPP

Najmniejsza działająca konfiguracja – bez API, bez komend zdalnych. Adres CPMS bierze ze zmiennej
`CPMS_URL` (jak w szybkiej ścieżce), a bez niej używa wpisanego adresu:

```yaml
# my-cpms.yaml
name: "Mój CPMS – smoke"

target:
  url: ${CPMS_URL:-wss://cpms-staging.firma.pl/ocpp/{id}}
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
  url: wss://cpms-staging.firma.pl/ocpp/{id}
  security:
    profile: 2                                   # 1 = Basic auth po ws://, 2 = TLS + Basic auth, 3 = TLS + certyfikat klienta
    password: "{{.ChargerID}}-${CPMS_CP_SECRET}" # hasło per ładowarka (szablon)
    ca_file: certs/staging-ca.pem                # gdy CPMS ma certyfikat z prywatnego CA
    # profil 3: client_ca: { cert: certs/ca.pem, key: certs/ca-key.pem } – evtest wystawi certyfikat każdej ładowarce
```

Szczegóły, certyfikaty testowe (`evtest certs`) i scenariusze bezpieczeństwa: [security.md](security.md).
Prostszy wariant z jednym hasłem dla całej floty nadal działa: `target.headers.Authorization`.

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

## Uruchamianie z Dockerem (bez Go)

Bez zainstalowanego Go `./run.sh evtest …` (albo `npm run evtest -- …`) uruchamia `evtest`
w kontenerze Dockera. Skrypt dba o to, żeby działało to tak samo jak lokalnie:

- **Zmienne środowiskowe są przekazywane do kontenera:** wszystkie `CPMS_*`, `STEVE_*`
  i `EVTEST_*`. Inne nazwy wskaż w `EVTEST_ENV`, oddzielone spacjami:
  ```bash
  CPMS_URL=wss://cpms-staging.firma.pl/ocpp/{id} CPMS_TOKEN=… ./run.sh evtest run -f my-cpms.yaml
  EVTEST_ENV="API_KEY PROXY_TOKEN" API_KEY=… ./run.sh evtest run -f my-cpms.yaml
  ```
  Dlatego w YAML najlepiej używać `${CPMS_…}` – sekrety zostają poza plikiem.
- **`localhost` wskazuje na Twój komputer.** W kontenerze `localhost` to sam kontener, więc
  `evtest` automatycznie zamienia `localhost` / `127.0.0.1` w adresach z definicji testu
  (`target.url`, `provision`, `commands`, cele `matrix`) na `host.docker.internal` i wypisuje
  o tym informację. CPMS uruchomiony lokalnie działa więc bez zmian w YAML:
  ```bash
  CPMS_URL=ws://localhost:8080/ocpp ./run.sh evtest run -f examples/smoke.yaml
  ```
  Na Linuksie CPMS musi nasłuchiwać na wszystkich interfejsach (`0.0.0.0`), nie tylko na
  `127.0.0.1`. Przepisywanie wyłączysz przez `EVTEST_HOST_ALIAS=` (pusta wartość).
- Plik YAML musi leżeć w katalogu repozytorium (jest montowany do kontenera jako `/work`).
- Adresy w akcjach `http` wewnątrz scenariuszy nie są przepisywane – użyj tam zmiennej.

`npm run steve` ma własną konfigurację sieci (kontener dołącza do sieci SteVe).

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
| `subprotocol_mismatch` | CPMS nie wybrał żadnej z oferowanych wersji (np. `target.protocol: ocpp1.6`, a CPMS obsługuje tylko 2.0.1) – ustaw właściwą wersję albo `auto` |
| `boot_rejected` / `boot_pending` | CPMS nie zna stacji – rejestracja (pytanie 3) |
| `authorize_rejected` | nieznany tag RFID (pytanie 5) |
| `cpms_command:…:failed` | błąd API CPMS – szczegóły w komunikacie checka |
| SKIP scenariuszy Remote Control | brak `target.commands` dla tych komend |

Każda ładowarka ma oś czasu zdarzeń w raporcie (`report.html`) przy niezaliczonych sprawdzeniach,
a `--trace plik.jsonl` zapisuje każdą ramkę OCPP – to najszybszy sposób, żeby zobaczyć, co
dokładnie odpowiedział CPMS.
