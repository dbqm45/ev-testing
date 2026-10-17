# Praca z SteVe

## Czym jest SteVe

[SteVe](https://github.com/steve-community/steve) to open-source'owy **Central System (CPMS)
dla protokołu OCPP**. Powstał w 2013 roku na RWTH Aachen; nazwa pochodzi od niemieckiego
*Steckdosenverwaltung* („zarządzanie gniazdkami”). Jest napisany w Javie (Spring Boot, baza
MariaDB/MySQL) i udostępniany na licencji GPL-3.0.

Co potrafi:
- przyjmuje połączenia ładowarek w OCPP 1.2, 1.5 i 1.6 (SOAP i JSON przez WebSocket),
- zarządza ładowarkami, tagami RFID, użytkownikami, rezerwacjami i transakcjami,
- wysyła komendy do ładowarek (zdalny start/stop, reset, odblokowanie, profile ładowania…)
  z panelu WWW i przez **REST API**,
- jego implementacja OCPP 1.6 jest używana w komercyjnym backendzie z certyfikacją OCA
  (sam SteVe jako projekt open-source certyfikatu nie ma).

To jeden z najczęściej używanych darmowych CPMS-ów – dobry, realistyczny punkt odniesienia.

## Jaką rolę pełni w tym projekcie

`evtest` testuje CPMS-y. Do tej pory sprawdzaliśmy go tylko na **mocku** (`evtest mock-cpms`),
napisanym razem z `evtest` – a to grozi tym, że obie strony mają te same założenia i te same
błędy. SteVe jest **niezależnym, prawdziwym CPMS-em**, więc:

1. **Waliduje `evtest`.** Jeśli wirtualne ładowarki zachowują się poprawnie wobec CPMS-a, którego
   nie pisaliśmy, mamy większą pewność, że zadziałają też wobec CPMS-a klienta.
   Pierwsza walidacja wykryła błąd w `evtest`, którego mock nie pokazał (reset zdalny nie był
   liczony jako reconnect) – naprawiony i pokryty testem.
2. **Pokazuje, jak testować prawdziwy system.** `examples/steve.yaml` to wzorzec dla własnego
   CPMS: rejestracja tagów przez API, komendy zdalne przez API, wykrywanie odmów w odpowiedziach.
3. **Jest przykładem wartości produktu.** Na świeżej bazie `evtest` wykrywa w SteVe realny błąd
   współbieżności (opis niżej) – dokładnie ten typ problemu, który ujawnia się dopiero przy
   podłączaniu floty.

Podział ról:

| | Mock CPMS | SteVe |
|---|---|---|
| Do czego | demo, szybkie testy, CI na każdym PR, celowo wstrzykiwane błędy | walidacja na prawdziwym CPMS, wzorzec integracji |
| Uruchomienie | w procesie `evtest`, sekundy | Docker (MariaDB + SteVe), pierwszy build kilka minut |
| Polecenia | `npm run demo`, `npm run smoke` | `npm run steve` |
| CI | `ci.yml` – każdy PR | `steve.yml` – ręcznie i co tydzień |

```
 evtest (wirtualna flota)                     Docker: deploy/steve/
┌──────────────────────┐   OCPP 1.6 / WS    ┌──────────────────────┐    ┌──────────┐
│ EVT-00001…EVT-00020 │ ─────────────────▶ │ SteVe 3.14.1 :8180   │ ─▶ │ MariaDB  │
│                      │   REST API (HTTP)  │  /steve/websocket/…  │    │ stevedb  │
│ provision, komendy   │ ─────────────────▶ │  /steve/api/v1/…     │    └──────────┘
└──────────────────────┘                    └──────────────────────┘
```

## Szybki start

Wymagany jest **Docker** (Docker Desktop na macOS/Windows). Go nie jest potrzebne.

```bash
npm run steve          # buduje i uruchamia SteVe, potem examples/steve.yaml
npm run steve:down     # zatrzymuje SteVe i usuwa jego bazę
```

To samo bez npm: `./run.sh steve`, `./run.sh steve-down`, `make steve`.

Co się dzieje po `npm run steve`:
1. `docker compose -f deploy/steve/docker-compose.yml up -d --build --wait` – buduje obrazy
   (przy pierwszym razie kompilacja SteVe ze źródeł, kilka minut) i czeka, aż baza i SteVe będą
   zdrowe,
2. uruchamia `evtest run -f examples/steve.yaml` (20 wirtualnych ładowarek, ok. 3 minuty),
3. wynik w konsoli z paskiem postępu, raporty w `evtest-report/` (`report.html`, `junit.xml`,
   `result.json`).

Po teście SteVe **działa dalej** – możesz zajrzeć do panelu i uruchamiać kolejne testy.

## Dostęp

| Co | Adres / wartość |
|---|---|
| Panel WWW | http://localhost:8180/steve/manager – login `admin`, hasło `1234` |
| Endpoint OCPP (JSON) | `ws://localhost:8180/steve/websocket/CentralSystemService/{chargeBoxId}` |
| REST API | `http://localhost:8180/steve/api/v1/…` – HTTP Basic, `admin` / `evtest` |
| Dokumentacja API | http://localhost:8180/steve/manager/swagger-ui/index.html |
| Baza | MariaDB w kontenerze `db` (wolumen `steve-db`), niewystawiona na zewnątrz |

Przykłady:

```bash
# lista tagów RFID
curl -u admin:evtest http://localhost:8180/steve/api/v1/ocppTags

# zdalny start sesji na ładowarce EVT-00001 (ładowarka musi być połączona)
curl -u admin:evtest -H 'Content-Type: application/json' \
  -X POST http://localhost:8180/steve/api/v1/operations/RemoteStartTransaction \
  -d '{"chargeBoxIdList":["EVT-00001"],"idTag":"EVTEST-00001"}'

# logi SteVe (każda ramka OCPP jest logowana)
docker compose -f deploy/steve/docker-compose.yml logs -f steve
```

## Jak jest zbudowane środowisko (`deploy/steve/`)

| Plik | Rola |
|---|---|
| `Dockerfile` | wieloetapowy build: `build` (kompilacja), `db` (MariaDB ze schematem SteVe), `app` (sam SteVe) |
| `build-steve.sh` | skrypt etapu `build`: tymczasowa MariaDB → kompilacja → zrzut schematu |
| `docker-compose.yml` | usługi `db` i `steve`, healthchecki, konfiguracja przez zmienne środowiskowe |

Dlaczego nie oficjalny obraz SteVe: **SteVe tworzy schemat bazy tylko podczas kompilacji**
(migracje Flyway zasilają generowanie kodu jOOQ), więc oficjalny `docker-compose` kompiluje
projekt Mavenem przy *każdym* starcie kontenera. Tutaj kompilacja odbywa się raz, przy budowaniu
obrazu, na tymczasowej bazie; zmigrowany schemat jest zrzucany (`mariadb-dump`) i ładowany do
docelowej bazy przy jej pierwszym starcie. Dzięki temu kolejne starty trwają kilkanaście sekund.

Konfiguracja SteVe (zmienne środowiskowe w `docker-compose.yml`, nadpisują
`application-docker.properties`):

| Zmienna | Wartość | Po co |
|---|---|---|
| `DB_IP` | `db` | adres bazy w sieci compose |
| `AUTO_REGISTER_UNKNOWN_STATIONS` | `true` | SteVe domyślnie odrzuca nieznane ładowarki; flota `evtest` ma generowane ID |
| `WEBAPI_VALUE` | `evtest` | włącza REST API (hasło użytkownika `admin` dla API) |

Wersję SteVe ustawia `ARG STEVE_VERSION` w `Dockerfile` (obecnie `steve-3.14.1`). Po zmianie
wersji: `npm run steve:down` (stary schemat nie pasuje do nowej wersji), potem `npm run steve`.

## Co testuje `examples/steve.yaml`

1. **Przygotowanie (`target.provision`)** – SteVe autoryzuje tylko znane tagi RFID, więc przed
   startem floty tag każdej ładowarki jest zakładany przez `POST /api/v1/ocppTags`
   (`maxActiveTransactionCount: -1` = bez limitu). Odpowiedź 422 („już istnieje”) jest
   akceptowana, więc kolejne uruchomienia działają bez czyszczenia bazy.
2. **Zestaw `conformance-ocpp16`** – BootNotification, Heartbeat, StatusNotification, zły tag
   RFID, pełna sesja, MeterValues, SuspendedEV, obsługa błędnych wiadomości (nieznana akcja,
   złe typy, brak pól, uszkodzony JSON), komendy zdalne.
3. **Komendy zdalne** – `target.commands` wywołują `/api/v1/operations/*`. SteVe **zawsze
   odpowiada HTTP 200**, a odpowiedź ładowarki umieszcza w treści, dlatego każda komenda ma
   `fail_if` (np. `"response":"Rejected"`, niepuste `errorResponses`/`exceptions`,
   `"taskFinished":false`).
4. **Chaos i obciążenie** – utrata sieci w trakcie ładowania (z kolejką offline), reconnect
   storm całej floty, jednoczesne sesje, awaria sprzętowa.

Progi: błędy OCPP ≤ 0,5%, latencja p95 ≤ 1 s, czas reconnectu ≤ 45 s.

## Jak czytać wyniki

**Oczekiwany wynik:** wszystko PASS, `smart_charging_limit` = SKIP (wyjaśnienie niżej).

**Znany błąd SteVe – FAIL w `fleet_bootstrap` na świeżej bazie.** Gdy kilkanaście *nowych*
stacji rejestruje się jednocześnie, MariaDB zgłasza deadlock przy zapisie złączy (tabela `evse`)
i SteVe odpowiada ładowarce `InternalError` na `StatusNotification`. W naszych próbach zdarzyło
się to w 5 z 7 uruchomień na pustej bazie. Raport pokazuje to tak:

```
fleet_bootstrap · OCPP error rate
  Charger: EVT-00002 (generic-dc-150, now online)
  Timeline:
       0.28s  connected
       0.30s  boot_accepted                        heartbeat interval 14400s
       0.37s  call_error:StatusNotification:InternalError Internal services failed …
```

W logach SteVe: `Deadlock found when trying to get lock`. Przy kolejnym uruchomieniu (stacje są
już w bazie) problem nie występuje. To **błąd SteVe, nie `evtest`** – celowo nie jest
maskowany, bo właśnie takie problemy platforma ma wykrywać.

**SKIP `smart_charging_limit`** – REST API SteVe przyjmuje tylko ID profilu ładowania
(`chargingProfilePk`), który trzeba wcześniej utworzyć w panelu WWW (*Data Management →
Charging Profiles*). Po utworzeniu profilu można dodać komendę `set_charging_profile` do
`examples/steve.yaml`:

```yaml
    set_charging_profile:
      method: POST
      url: http://${STEVE_HOST:-localhost:8180}/steve/api/v1/operations/SetChargingProfile
      basic_auth: ${STEVE_API_AUTH:-admin:evtest}
      body: '{"chargeBoxIdList":["{{.ChargerID}}"],"chargingProfilePk":1,"connectorId":{{.ConnectorID}}}'
      fail_if: ['"response":"Rejected"', '"errorResponses":[{', '"exceptions":[{', '"taskFinished":false']
```

## Typowe zadania

```bash
# tylko wybrane scenariusze
./run.sh steve --only remote_start_stop,network_loss

# większa flota
./run.sh steve --chargers 200

# SteVe już działa – sam test (z Go)
STEVE_HOST=localhost:8180 go run ./cmd/evtest run -f examples/steve.yaml

# test różnicowy: dwie wersje SteVe
./run.sh steve --report-dir evtest-report/v3.14.1 --target-version 3.14.1
#   zmień STEVE_VERSION w deploy/steve/Dockerfile, npm run steve:down, potem:
./run.sh steve --report-dir evtest-report/vNEW --target-version NEW
./run.sh evtest compare evtest-report/v3.14.1/result.json evtest-report/vNEW/result.json

# czysta baza (np. żeby odtworzyć deadlock przy rejestracji)
npm run steve:down && npm run steve
```

Zmienne: `STEVE_HOST` (domyślnie `localhost:8180`; w trybie Docker `run.sh` ustawia
`steve:8180` i dołącza kontener `evtest` do sieci compose), `STEVE_API_AUTH` (domyślnie
`admin:evtest`).

## Rozwiązywanie problemów

| Objaw | Przyczyna / rozwiązanie |
|---|---|
| Pierwszy `npm run steve` trwa kilka minut | kompilacja SteVe ze źródeł – tylko za pierwszym razem (i po zmianie wersji) |
| `port is already allocated` (8180) | coś innego używa portu 8180 – zatrzymaj to albo zmień mapowanie portów w `docker-compose.yml` |
| Build się wywraca na pobieraniu zależności | SteVe pobiera część zależności z `jitpack.io` i Maven Central – sprawdź dostęp do sieci/proxy; za proxy firmowym użyj `--build-arg BUILD_IMAGE=<obraz z certyfikatem proxy>` |
| Wszystkie ładowarki `connect_failed` | SteVe nie wystartował – `docker compose -f deploy/steve/docker-compose.yml logs steve` |
| Sesje odrzucone (`authorize_rejected`) | tagi nie zostały założone – sprawdź check `provisioning: register RFID tags` w `fleet_bootstrap` |
| Chcę zacząć od zera | `npm run steve:down` usuwa bazę razem z wolumenem |

## SteVe w CI

`.github/workflows/steve.yml` buduje SteVe, uruchamia `examples/steve.yaml` i zapisuje raport jako
artefakt `evtest-steve-report`. Działa ręcznie (*Actions → SteVe → Run workflow*) i w każdy
poniedziałek. Nie jest częścią sprawdzeń PR-ów: budowanie trwa kilka minut, a niedeterministyczny
deadlock SteVe czerwieniłby niezwiązane zmiany.

## Własny CPMS zamiast SteVe

`examples/steve.yaml` to dobry punkt startowy dla własnego systemu – zmień:
1. `target.url` na endpoint OCPP waszego CPMS (`{id}` = ID ładowarki),
2. `target.provision` na wywołania, które zakładają w waszym CPMS tagi RFID / stacje,
3. `target.commands` na wasze API (zmienne: `.ChargerID`, `.ChargerTag`, `.ConnectorID`,
   `.TransactionID`), z `fail_if`, jeśli API zwraca HTTP 200 również przy odmowie.

Pełny przewodnik po podłączaniu innego CPMS (pytania do zespołu CPMS, konfiguracja krok po
kroku, diagnostyka): [connecting-cpms.md](connecting-cpms.md). Referencja pól:
[scenarios.md](scenarios.md).
