# Słownik języka wszechobecnego (MVP)

Opracowany z `docs/CONCEPT.md` (§1–§3, §10, §11, §16) i skilla `dom-ev-charging` dla zespołu budującego MVP platformy
testowania infrastruktury ładowania EV. Zasada: pojęcia **naszej** domeny (testowanie) po polsku z nazwą modelu po
angielsku; pojęcia **branżowe OCPP** zostają w oryginale i nie są tłumaczone.

## 1. Słowa dwuznaczne — rozstrzygnięcia (czytaj najpierw)

| Słowo z CONCEPT.md | Znaczenia, które się mieszają | Ustalenie dla modelu |
|---|---|---|
| **scenario** | definicja z biblioteki (§2) vs konkretne wykonanie (§5 `TC-342`, §11 lista failures) | definicja = `ScenarioDefinition` (+ `ScenarioRevision`); wykonanie = `ScenarioExecution`. Nigdy jedno słowo na oba. |
| **test** | przypadek testowy, pojedyncze wykonanie, cały przebieg wydania | przypadek/definicja = `ScenarioDefinition`; całość uruchomiona dla wydania = `TestRun`; jeden scenariusz w ramach przebiegu = `ScenarioExecution`. |
| **charger** | Charge Point (urządzenie), EVSE (miejsce ładowania), connector (wtyczka) | jednostka operacyjna to **EVSE**; `VirtualCharger` = jeden Charge Point zawierający 1..n EVSE; `connectorId` z OCPP 1.6 to szczegół wersji protokołu, nie pojęcie domeny. |
| **session** | sesja ładowania (symulowana), transakcja OCPP, przebieg testu | sesja ładowania = `SimulatedChargingSession`; jej odbicie w protokole = transakcja OCPP (`transactionId`); przebieg testu = `TestRun`. |
| **fleet** | nasza flota wirtualna vs prawdziwa flota CPO (Digital Twin, §V6) | w MVP **wyłącznie** flota wirtualna = `Fleet`. Prawdziwa flota nie istnieje w modelu MVP. |
| **latency** | „API latency” i „OCPP latency” (§8) | dwie różne metryki z różnym zasięgiem; `Measurement` zawsze nosi `metricName` + jednostkę + zasięg. → otwarte pytanie O-2. |
| **error rate** | brak mianownika (§10 `max_error_rate: 0.1%`) | rozstrzygnięte 2026-10-12: mianownik = wszystkie komunikaty OCPP wysłane w `TestRun`. `ErrorRate` ma **jawny** mianownik w nazwie. |
| **status** | status połączenia, status EVSE wg OCPP, status werdyktu, status dostarczenia do CI | cztery różne pojęcia: `OcppLinkState`, `EvseOperationalState`, `Verdict`, `DeliveryState`. Słowa „status” bez przymiotnika nie używamy. |
| **chaos / fault** | awaria sieci (MVP), awaria ładowarki, awaria CPMS (§9) | w MVP tylko **awaria łącza** (`NetworkFault`). Awarie sprzętu i CPMS to przyszły kontekst. |

## 2. Domena testowania (nasz język)

| Termin PL | Model (EN) | Definicja |
|---|---|---|
| Definicja scenariusza | `ScenarioDefinition` | Nazwany, parametryzowany przepis na test: kroki w czasie, akcje, oczekiwania i domyślne progi. Nie zawiera wyniku. |
| Rewizja scenariusza | `ScenarioRevision` | Niezmienna, wersjonowana postać definicji. Raz opublikowana, nigdy nie zmieniana — tylko zastępowana nową rewizją. |
| Biblioteka scenariuszy | `ScenarioLibrary` | Zbiór rewizji oferowanych użytkownikowi, z kategorią i okresem ważności. W MVP 15 pozycji z §16. |
| Krok scenariusza | `ScenarioStep` | Akcja wykonywana w zadanym momencie od startu scenariusza (`at: 10s`) na wybranym podzbiorze floty. |
| Flota wirtualna | `Fleet` | Efemeryczny zestaw wirtualnych ładowarek na jeden `TestRun`, o **jednej** wersji OCPP (`ocppVersion` — 1.6J albo 2.0.1, bez miksu) i jednym `CpmsEndpoint`; modele producentów w jej obrębie mogą się różnić. Flota jest też zasięgiem unikalności `ChargePointId`. |
| Identyfikator ładowarki | `ChargePointId` | Identyfikator wirtualnej ładowarki w ścieżce URL WebSocket, **unikalny w ramach jednej floty, nie globalnie w CPMS pod testem** — ten sam identyfikator w dwóch różnych flotach jest poprawny. |
| Wybór floty | `FleetSelection` | Deterministyczny wybór podzbioru ładowarek (predykat + udział procentowy + `seed`). Zapisywany, żeby przebieg był odtwarzalny. |
| Plan testu (test-jako-kod) | `TestPlan` | Dokument klienta (YAML z §10): nazwa wydania, środowisko, flota, lista scenariuszy, progi. |
| Rewizja planu testu | `TestPlanRevision` | Niezmienny zrzut planu przypięty do przebiegu (wraz z odnośnikiem do commita). Gwarantuje, że wiadomo, co dokładnie zostało uruchomione. |
| Przebieg testu | `TestRun` | Jedno wykonanie planu testu dla jednego wydania CPMS; nosi werdykt. |
| Wykonanie scenariusza | `ScenarioExecution` | Jeden scenariusz w ramach przebiegu, z własnym werdyktem i pomiarami. |
| Wydanie pod testem | `ReleaseUnderTest` | Co testujemy: wersja CPMS, commit, adres środowiska efemerycznego, identyfikator uruchomienia potoku. |
| Środowisko efemeryczne | `EphemeralEnvironment` | Jednorazowa instancja CPMS postawiona na czas przebiegu i usuwana po nim (§10). |
| Werdykt | `Verdict` | `PASSED` · `FAILED` · `ERRORED` · `ABORTED`. `FAILED` = wydanie nie spełnia oczekiwań. `ERRORED` = **nasza** platforma nie zdołała wykonać testu (nie jest to ocena wydania). |
| Oczekiwanie | `Expectation` | Sprawdzalne zdanie o zachowaniu CPMS zapisane w scenariuszu, np. „po przywróceniu sieci `BootNotification` kończy się `Accepted`”. |
| Wynik oczekiwania | `ExpectationOutcome` | `MET` · `VIOLATED` · `NOT_OBSERVED`. Trzecia wartość jest osobna, bo brak obserwacji nie znaczy to samo co naruszenie. |
| Próg | `Threshold` | Nazwany evaluator z parametrem: `max_error_rate`, `max_latency_p95`, `max_reconnect_time` (§10). |
| Naruszenie progu | `ThresholdViolation` | Przekroczenie progu z wartością zmierzoną, wartością progu i zasięgiem pomiaru. |
| Pomiar | `Measurement` | Wartość z jednostką, rodzajem statystyki (liczba, średnia, p95, max), liczebnością próby i okresem. |
| Obserwacja | `Observation` | Pojedynczy zarejestrowany fakt z przebiegu (komunikat protokołu, zmiana stanu, wstrzyknięta awaria) ze znacznikiem czasu i `CorrelationId`. |
| Dowód | `Evidence` | Wycinek obserwacji uzasadniający werdykt: linia czasu, oczekiwano vs otrzymano (§11). |
| Identyfikator korelacji | `CorrelationId` | Jedno pojęcie wspólne dla wszystkich kontekstów i dla Observability — wiąże przebieg, scenariusz, ładowarkę i komunikat (§12). |
| Linia czasu | `Timeline` | Uporządkowany ciąg obserwacji dla jednej ładowarki lub jednego scenariusza (§11 drill-down). |
| Brama potoku | `PipelineGate` | Punkt, w którym werdykt zamienia się w decyzję potoku CI (kod wyjścia, check run, webhook). |
| Opublikowany werdykt | `PublishedVerdict` | Werdykt wysłany na zewnątrz w stabilnym, wersjonowanym formacie; dostarczany idempotentnie. |
| Wyrocznia testu | `Oracle` | Reguła rozstrzygająca, czy zaobserwowane zachowanie jest poprawne. W MVP wyrocznią są **wyłącznie** jawne oczekiwania i progi. |
| Regresja | — | Pogorszenie względem poprzedniego wydania (§5, §7). **Poza MVP** — brak modelu linii odniesienia. |
| Wstrzyknięcie awarii | `NetworkFaultInjected` | Celowe pogorszenie warunków łącza między ładowarką a CPMS (§3). |
| Warunki łącza | `LinkConditions` | Deklarowany stan łącza: opóźnienie, jitter, utrata pakietów, limit pasma, rozłączenie, błąd DNS, reset TCP. |

## 3. Domena ładowania EV i OCPP (terminy w oryginale)

| Termin | Definicja w kontekście MVP |
|---|---|
| **CPMS** / **CSMS** / **Central System** | Backend operatora sterujący ładowarkami — **system pod testem (SUT)**. Trzy nazwy tej samej roli: slang branżowy / OCPP 2.0.1 / OCPP 1.6. |
| **CPO** (Charge Point Operator) | Operator sieci punktów ładowania — nasz klient (razem z dostawcami CPMS i producentami ładowarek). |
| **eMSP** | Dostawca usług e-mobility dla kierowcy. **Nieistotny w MVP** — nie ma roamingu ani kierowcy. |
| **Charge Point** / **Charging Station** | Fizyczne urządzenie, klient OCPP; inicjuje połączenie do CPMS. Nasz `VirtualCharger` odgrywa tę rolę. |
| **EVSE** | Jednostka ładująca **jedno auto naraz** — jednostka „wolne/zajęte” i miejsce startu transakcji. |
| **Connector** | Wtyczka (Type 2, CCS2, CHAdeMO). Na EVSE aktywna jedna naraz. Dwa złącza na jednym EVSE to jedno miejsce ładowania. |
| **BootNotification** | Pierwszy komunikat po otwarciu WebSocket: dane rejestracyjne; odpowiedź `Accepted` / `Pending` / `Rejected` plus interwał Heartbeatu. |
| **Heartbeat** | Keep-alive w stałym interwale; odpowiedź nosi czas UTC (synchronizacja zegara). |
| **StatusNotification** | Zgłoszenie zmiany stanu. **Dwa słowniki:** OCPP 1.6 — `Available`, `Preparing`, `Charging`, `SuspendedEV`, `SuspendedEVSE`, `Finishing`, `Reserved`, `Unavailable`, `Faulted`; OCPP 2.0.1 — `Available`, `Occupied`, `Reserved`, `Unavailable`, `Faulted` (stan ładowania niesie `TransactionEvent`). |
| **Authorize** | Walidacja `idTag` / `idToken` przed ładowaniem. |
| **StartTransaction** / **StopTransaction** | Start i koniec sesji ładowania w **OCPP 1.6**; `transactionId` nadaje CPMS. |
| **TransactionEvent** | Zdarzenie transakcji `Started` / `Updated` / `Ended` w **OCPP 2.0.1**, z `seqNo` (numer kolejny per transakcja). |
| **MeterValues** | Telemetria sesji: energia, moc, napięcie, prąd, temperatura, SoC. |
| **RemoteStartTransaction** / **RemoteStopTransaction** | Zdalny start i stop sesji zlecany przez CPMS (w 2.0.1: `RequestStartTransaction` / `RequestStopTransaction`). |
| **Reset** | Soft albo hard reset ładowarki zlecony przez CPMS. |
| **Call** / **CallResult** / **CallError** | Ramki OCPP nad WebSocket (`[2, id, Action, payload]` / `[3, …]` / `[4, …]`). Reguła protokołu: **maksymalnie jedno niezakończone żądanie na raz**, typowy timeout odpowiedzi ~30 s. |
| **Local Authorization List** | Lista tagów wysyłana przez `SendLocalList`; pozwala autoryzować lokalnie po utracie łączności. |
| **Offline charging** | Praca po utracie WebSocket: autoryzacja lokalna, buforowanie komunikatów, wysłanie po reconnect (w 2.0.1 z `seqNo`, więc CPMS widzi luki). |
| **Security Profile 1 / 2 / 3** | Basic Auth na `ws://` · TLS + Basic Auth na `wss://` · mTLS. W MVP `[założenie]` profile 1 i 2. |
| **OCA** (Open Charge Alliance) | Organizacja standaryzująca OCPP; prowadzi program certyfikacji (conformance, interoperability) — kontekst dla przyszłego Conformance Testing (§5). |
| **OCPI**, **CDR**, taryfa, roaming, **ISO 15118**, Plug & Charge, Smart Charging | **Świadomie poza modelem MVP.** Symulujemy ruch sterujący, nie rozliczamy energii ani nie obsługujemy kierowcy. Wpisane tu, żeby nikt nie wciągnął ich do modelu „bo to domena EV”. |
