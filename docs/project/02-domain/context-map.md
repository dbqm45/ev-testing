# Mapa kontekstów MVP

Wycięta z `docs/CONCEPT.md` §16 (zakres MVP) dla solution-architect i zespołu budującego MVP. Granice domenowe, nie
komponenty wdrożeniowe — celowo różnią się od diagramu technicznego z §14 (patrz „Czym to się różni od §14”).

## 1. Konteksty i odpowiedzialności

| Kontekst | Typ | Pytanie kluczowe, na które odpowiada | Główne pojęcia | Czego NIE robi |
|---|---|---|---|---|
| **Projektowanie scenariuszy** (Scenario Design) | core | „Co ma być przetestowane i jaki wynik uznajemy za dobry?” | `ScenarioDefinition`, `ScenarioRevision`, `ScenarioStep`, `Expectation`, `Threshold`, `TestPlan`, `TestPlanRevision` | nie uruchamia niczego, nie zna wyników, nie zna OCPP poza nazwami akcji jako danymi |
| **Wykonanie testu** (Test Execution) | core | „Czy to wydanie przechodzi i na jakim dowodzie?” | `TestRun`, `ScenarioExecution`, `Verdict`, `Measurement`, `ThresholdViolation`, `Evidence`, `ReleaseUnderTest` | nie interpretuje semantyki OCPP, nie zarządza procesami ładowarek, nie rozmawia z CI |
| **Symulacja floty** (Fleet Simulation) | core | „Jak zachowuje się N ładowarek wobec CPMS, także gdy sieć zawodzi?” | `VirtualCharger`, `Fleet`, `ChargerModelProfile`, `Evse`, `SimulatedChargingSession`, `LinkConditions`, `OfflineMessageBuffer` | nie zna pojęcia wydania, progu ani werdyktu; nie ocenia, czy CPMS zachował się dobrze — tylko relacjonuje fakty |
| **Brama potoku CI** (Pipeline Gate) | supporting | „Jak przekazać werdykt do potoku raz i jednoznacznie?” | `PublishedVerdict`, `GateDecision`, `PublicationTarget`, `DeliveryState` | nie liczy werdyktu, nie zna scenariuszy ani ładowarek |

Poza naszymi granicami: **CPMS pod testem** (system zewnętrzny, cudzy), **potok CI klienta** (GitHub Actions, GitLab CI),
**stos Observability** (OTel, Prometheus, Grafana, Loki — generic, NFR), **mechanizm kształtowania łącza**
(tc/netem, Toxiproxy — narzędzie infrastrukturalne za portem).

## 2. Diagram (ASCII)

```
                 ┌──────────────────────────┐
                 │   Potok CI klienta        │  (GitHub Actions / GitLab CI)
                 │   git push → build        │
                 └────────────┬──────────────┘
                              │ trigger + odbiór wyniku
                     ACL      ▼      Published Language: TestVerdict v1
                 ┌──────────────────────────┐
                 │  Brama potoku CI          │  supporting
                 │  (Pipeline Gate)          │
                 └──────┬───────────▲────────┘
       komenda          │           │  zdarzenie
  RequestTestRun (OHS)  │           │  TestRunCompleted (PL)
                        ▼           │
 ┌───────────────────┐  ┌───────────┴──────────────┐
 │ Projektowanie     │  │   Wykonanie testu         │  core
 │ scenariuszy       │─►│   (Test Execution)        │
 │ (Scenario Design) │  │                           │
 │                   │  │  TestRun = saga przebiegu │
 │ core              │  └──────┬──────────────▲─────┘
 └───────────────────┘   komendy│              │ zdarzenia telemetrii
   PL: TestPlanRevision  (OHS)  │              │ (ACL zawęża język OCPP)
       ScenarioRevision         ▼              │
                        ┌──────────────────────┴────┐
                        │   Symulacja floty          │  core
                        │   (Fleet Simulation)       │
                        │                            │
                        │  Fleet · VirtualCharger    │
                        │  LinkConditions            │
                        └───────┬──────────────┬─────┘
                  port LinkShaper│              │ port OcppTransport
                        ACL      ▼              ▼   ACL (biblioteka OCPP)
                        ┌────────────┐   ┌──────────────────┐
                        │ tc/netem   │   │  CPMS pod testem │  Conformist
                        │ Toxiproxy  │   │  (SUT, cudzy)    │  do OCPP 1.6 / 2.0.1
                        └────────────┘   └──────────────────┘

   CorrelationId ─────────── przechodzi przez wszystkie konteksty ──────────► Observability (generic)
```

```mermaid
flowchart LR
  CI[Potok CI klienta - zewnetrzny] -- "ACL: payload CI -> ReleaseUnderTest" --> Gate[Brama potoku CI - supporting]
  Gate -- "OHS: RequestTestRun" --> Exec[Wykonanie testu - core]
  Exec -- "PL: TestVerdict v1" --> Gate
  Design[Projektowanie scenariuszy - core] -- "PL: TestPlanRevision, ScenarioRevision" --> Exec
  Exec -- "OHS: ProvisionFleet, RunStep, InjectFault, TearDown" --> Fleet[Symulacja floty - core]
  Fleet -- "zdarzenia telemetrii, ACL w Wykonaniu" --> Exec
  Fleet -- "Conformist: OCPP 1.6 / 2.0.1 jako Published Language" --> CPMS[CPMS pod testem - zewnetrzny]
  Fleet -- "ACL: port LinkShaper" --> Netem[tc/netem, Toxiproxy - narzedzie]
  Exec -- "Separate Ways + CorrelationId" --> Obs[Observability - generic]
```

## 3. Relacje i wzorce integracji

| # | Relacja | Wzorzec | Upstream → downstream | Kontrakt (wersjonowany) | Właściciel | Uzasadnienie |
|---|---|---|---|---|---|---|
| R1 | Potok CI klienta → Brama potoku CI | **ACL** (po naszej stronie) | CI → Brama | webhook potoku, payload producenta CI | my (adapter per producent) | Nie mamy wpływu na kształt payloadu GitHuba i GitLaba; tłumaczymy go na `ReleaseUnderTest`, żeby nie wpuścić obcego modelu do środka. |
| R2 | Brama potoku CI → Wykonanie testu | **Open Host Service** | Brama → Wykonanie | komenda `RequestTestRun(testPlanRef, releaseUnderTest, idempotencyKey)` | Wykonanie testu | Jedno stabilne wejście dla wszystkich wyzwalaczy (CI, konsola web, ponowienie ręczne). Idempotencja, bo CI potrafi dublować webhooki. |
| R3 | Wykonanie testu → Brama potoku CI | **Published Language** (`TestVerdict v1`) | Wykonanie → Brama | zdarzenie `TestRunCompleted` + schemat `TestVerdict v1` | Wykonanie testu | Konsumenci zewnętrzni (webhooki klienta) przyjmują nasz format; dlatego to jawny, wersjonowany język publiczny, a nie wewnętrzny model. |
| R4 | Projektowanie scenariuszy → Wykonanie testu | **Published Language** + organizacyjnie **Partnership** | Projektowanie → Wykonanie | niezmienne `TestPlanRevision` i `ScenarioRevision` (schemat wersjonowany) | Projektowanie scenariuszy | Wykonanie dostaje **zrzut**, nie referencję do żywej definicji — inaczej zmiana scenariusza unieważniałaby historyczne werdykty. Nie Conformist, bo oba konteksty są core i nasze: język projektujemy pod konsumenta. W MVP jeden zespół prowadzi oba, więc faktyczna relacja zespołowa to Partnership (ryzyko: wspólny schemat trzeba trzymać minimalny). |
| R5 | Wykonanie testu → Symulacja floty (komendy) | **Customer/Supplier** + **OHS** (moduł głęboki) | Wykonanie (customer) ← Symulacja (supplier) | `ProvisionFleet(spec)`, `AwaitAllOnline(timeout)`, `ExecuteStep(selection, action)`, `InjectNetworkFault(selection, conditions)`, `TearDownFleet` | Symulacja floty | Krawędź jest mała i stabilna, a cała złożoność OCPP i stanów zostaje w środku. Wykonanie testu nie wie, że pod spodem jest WebSocket i `transactionId`. |
| R6 | Symulacja floty → Wykonanie testu (telemetria) | **ACL** po stronie Wykonania; styl: **event-carried state transfer** dla pomiarów + **event notification** dla dowodu | Symulacja → Wykonanie | zdarzenia domenowe Symulacji (patrz `concepts/virtual-charger-fleet.md`) → `Observation` / `Measurement` | Symulacja publikuje, Wykonanie tłumaczy | Wykonanie musi oceniać progi lokalnie, bez dopytywania (pomiary jadą w zdarzeniu). Ale dowodu rzędu milionów komunikatów nie wolno nosić w zdarzeniach — zdarzenie niesie `CorrelationId` i odnośnik do magazynu dowodu. ACL pilnuje, żeby nazwy komunikatów OCPP weszły do Wykonania jako **dane** (`messageName`), nie jako zachowanie. |
| R7 | Symulacja floty → CPMS pod testem | **Conformist** do OCPP; OCPP jako **Published Language**; biblioteka protokołu za **ACL** | CPMS/standard → Symulacja | OCPP 1.6 (JSON/WebSocket) i OCPP 2.0.1, wersja **i edycja** zapisana w `CpmsEndpoint` | Open Charge Alliance (standard) | Standardu nie negocjujemy — jesteśmy Conformist. Ale bibliotekę izolujemy portem `OcppTransport`; kryterium ukończenia izolacji jest sprawdzalne: import pakietu OCPP występuje **tylko** w katalogu adaptera (reguła w CI, nie pamięć). |
| R8 | Symulacja floty → mechanizm kształtowania łącza | **ACL** (port `LinkShaper`) | narzędzie → Symulacja | `apply(conditions)` / `clear()` na identyfikator łącza | my | Domena zapisuje **deklarowane** warunki łącza i **obserwowany** skutek; sposób ich uzyskania (tc/netem, Toxiproxy, eBPF później) to wymienny adapter. |
| R9 | Wszystkie konteksty → Observability | **Separate Ways** z jednym wspólnym pojęciem | — | `CorrelationId` propagowany w każdej komendzie i zdarzeniu | my | Stos Observability jest generic i nie ma modelu domenowego (§12). Jedyna cena integracji: identyfikator korelacji jako obiekt wartości w każdym kontekście. |

**Gwarancje dostarczenia.** R3 i R6 są „co najmniej raz”, więc odbiorcy muszą być idempotentni
(klucz: `CorrelationId` + numer kolejny zdarzenia). Zapis stanu i publikacja zdarzenia w jednej transakcji → outbox
(R3 jest krytyczny: zgubiony werdykt zawiesza potok klienta). Przebieg testu jest **sagą** w Wykonaniu testu
z jawną kompensacją „zawsze zwiń flotę” — porzucona flota 1000 instancji kosztuje pieniądze.

**Weryfikacja granic pomiarem.** Przed implementacją warto zmierzyć sprzężenie pary R5/R6 (Wykonanie ↔ Symulacja) —
to najbardziej obciążona krawędź. Spodziewane sprzężenie przez granicę: nazwa i typ (słabe, statyczne). Sygnał, że
granica przecieka: wspólna transakcja, wymagana kolejność wywołań po stronie klienta albo dane, które muszą się
„zgadzać” w obu kontekstach.

## 4. Czym to się różni od diagramu §14 CONCEPT.md

| §14 (architektura docelowa) | MVP (granica domenowa) | Dlaczego |
|---|---|---|
| Test Orchestrator + Test Results & Analytics jako osobne komponenty | **jeden** kontekst Wykonanie testu | Orkiestracja i werdykt mają ten sam niezmiennik („werdykt powstaje raz, z kompletnych wyników scenariuszy”) i ten sam język. Rozdzielenie ich na starcie wymusiłoby rozproszoną transakcję wokół werdyktu. |
| Fleet Manager osobno od Virtual Charger | **jeden** kontekst Symulacja floty (dwa agregaty: `Fleet` i `VirtualCharger`) | To ten sam język i ten sam rytm zmian. `Fleet` pilnuje unikalności `ChargePointId` i limitu rozmiaru — niezmiennik wymagający natychmiastowej spójności, więc nie może przechodzić przez granicę kontekstu. |
| Fault Injection jako warstwa między ładowarką a CPMS | **moduł wewnątrz** Symulacji floty (VO `LinkConditions`) | Niezmiennik „ładowarka z zerwanym łączem nie wysyła komunikatów OCPP” musi być natychmiast spójny ze stanem ładowarki. Osobny kontekst wraca na stole przy V2, gdy dojdą awarie sprzętu i awarie CPMS (§9). |
| Observability (Logs/Metrics/Traces) jako element diagramu | **poza domeną** | To NFR i infrastruktura. Domena potrzebuje z tego jednego pojęcia: `CorrelationId`. |
| Web Console | **poza modelem MVP** jako kontekst; read modele należą do Wykonania testu | Dashboard (§11) to projekcja, nie źródło prawdy. |

## 5. Przyszłe konteksty (NIE modelować teraz)

Z §4–§9 i §13 CONCEPT.md, jako ostrzeżenie przed wciąganiem ich do MVP: **Conformance Testing** (macierz pokrycia
i raport zgodności z OCA), **Firmware Compatibility** (macierz CPMS × firmware × OCPP), **Production Replay**
(nagrywanie, sanityzacja i odtwarzanie ruchu produkcyjnego — własny kontekst z danymi osobowymi i wymaganiami RODO),
**Differential Testing** (porównanie dwóch wersji CPMS i wykrycie regresji — tu wraca problem wyroczni),
**Chaos Library** (awarie sprzętu i CPMS), **Load/Scale** (10k–100k, szukanie punktu załamania),
**Digital Twin** prawdziwej floty, **AI Analysis & Test Generation**.
Każdy z nich zmienia istniejące konteksty tylko przez rozszerzenie języka publicznego (R3, R4, R6), nie przez
przebudowę agregatów — jeśli okaże się inaczej, granice MVP były źle postawione i trzeba wrócić do `strategic.md`.
