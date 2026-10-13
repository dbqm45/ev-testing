# Konteksty: Projektowanie scenariuszy i Wykonanie testu — core

Model wewnętrzny dwóch kontekstów core, z `docs/CONCEPT.md` §2, §3, §5, §10, §11 i §16, dla solution-architect
i wykonawców. Granice i relacje: [../context-map.md](../context-map.md). Pojęcia: [../glossary.md](../glossary.md).

Dwa konteksty w jednym pliku, bo stykają się jednym kontraktem (`TestPlanRevision`) i czyta się je razem.
Granica między nimi jest jednak realna i opisana w sekcji 0.

## 0. Dlaczego definicja i wykonanie to osobne konteksty (i osobne agregaty)

To była główna decyzja modelarska tego obszaru. `Scenario` w CONCEPT.md występuje w dwóch znaczeniach: jako pozycja
w bibliotece (§2) i jako wykonanie z wynikiem (§5 `TC-342`, §11 lista failures). Rozdzielam je, bo:

1. **Archetyp Product.** `ScenarioDefinition` to *typ* (parametry jako cechy), `ScenarioExecution` to *egzemplarz*
   śledzony indywidualnie. Zlanie typu z egzemplarzem to klasyczna pułapka tego archetypu — kończy się jedną klasą
   z flagami i polem „wynik”, które dla definicji nic nie znaczy.
2. **Odtwarzalność i wyjaśnialność.** Werdykt sprzed trzech tygodni musi dać się wyjaśnić w kategoriach scenariusza,
   **jakim był wtedy**. Dlatego przebieg przypina niezmienną `ScenarioRevision` i `TestPlanRevision`, a nie żywą
   definicję. Bez tego rozdzielenia edycja progu unieważnia całą historię.
3. **Inne niezmienniki.** Definicja pilnuje poprawności *przepisu* (kroki, parametry, znane typy progów). Przebieg
   pilnuje poprawności *wykonania* (cykl życia, jednorazowość werdyktu, kompletność wyników).
4. **Inny rytm i inni aktorzy.** Scenariusz pisze i publikuje człowiek; przebieg uruchamia potok CI dziesiątki razy
   dziennie.

Cztery agregaty, nie jeden: `ScenarioDefinition` i `TestPlan` (kontekst A) oraz `TestRun` i `ScenarioExecution`
(kontekst B).

---

# A. Projektowanie scenariuszy (Scenario Design)

**Zdanie-odpowiedzialność:** opisać, co ma być przetestowane i jaki wynik uznajemy za dobry — w formie niezmiennej,
wersjonowanej i walidowalnej przed uruchomieniem czegokolwiek.

## A1. Agregat `ScenarioDefinition`

**Korzeń:** `ScenarioId` + numer rewizji. **Granica:** jedna definicja scenariusza wraz z krokami, parametrami,
oczekiwaniami i progami domyślnymi — wszystko musi być spójne w jednym momencie publikacji.

| Element | Rodzaj | Zawartość |
|---|---|---|
| `ScenarioRevision` | encja (wersja) | numer, `publishedAt`, `validity` (okres oferowania w bibliotece), autor |
| `ScenarioCategory` | VO | `connectivity` · `charging` · `remote_control` · `fleet_chaos` (§2) |
| `ParameterDefinition` | VO (0..n) | nazwa, typ, czy wymagany, ograniczenie (lista dopuszczalnych wartości, zakres, jednostka) — **cechy, nie kolumny** |
| `ScenarioStep` | encja (1..n) | `at` (offset od startu), `action`, `targetSelector`, argumenty akcji |
| `StepAction` | VO (warianty) | `connect` · `boot` · `plug_in` · `authorize` · `start_session` · `report_meter_values` · `stop_session` · `reset` · `disconnect` · `reconnect` · `latency` · `packet_loss` · `await_all_online` |
| `TargetSelector` | VO | `all` · `percentage(p)` · `count(n)` · `byModel(profile)` — bez `seed` (ziarno nadaje przebieg) |
| `Expectation` | VO (0..n) | sprawdzalne zdanie: oczekiwany komunikat/odpowiedź/przejście stanu, okno czasowe, kategoria (`conformance`/`reliability`/`performance` — → O-6) |
| `ThresholdSpec` | VO (0..n) | typ evaluatora + parametr + **zasięg oceny** (`run` albo `scenario`): `max_error_rate` → `run`, `max_latency_p95` → `run`, `max_reconnect_time` → `scenario` (§10, zasięgi rozstrzygnięte 2026-10-12 — B1a) |

**Niezmienniki:** opublikowana rewizja jest **niezmienna** (zmiana = nowa rewizja) · offsety kroków nieujemne
i uporządkowane · każdy parametr użyty w kroku jest zadeklarowany · `percentage` w zakresie 0–100 · każdy
`ThresholdSpec` ma **znany** typ evaluatora **i jawny zasięg oceny** · wycofanie scenariusza zamyka okres ważności, nie usuwa rewizji
(stare przebiegi muszą pozostać wyjaśnialne) · każdy krok ma co najmniej jedno oczekiwanie **albo** jawną adnotację,
że jest tylko akcją przygotowującą (inaczej scenariusz niczego nie sprawdza — pułapka „testu, który zawsze
przechodzi”).

**Biblioteka scenariuszy** (`ScenarioLibrary`) w MVP jest **read modelem** nad opublikowanymi rewizjami
(kategoria, opis, okres ważności) — nie osobnym agregatem. Pełny archetyp `CatalogEntry` (wiele wpisów na jeden typ,
kanały, nazwy marketingowe) jest tu na zapas.

MVP to 15 pozycji z §16: `BootNotification`, `Heartbeat`, `Authorize`, `StartTransaction`, `StopTransaction`,
`MeterValues`, `RemoteStart`, `RemoteStop`, `Reset`, `reconnect`, `network outage`, `packet loss`, `latency`,
`simultaneous reconnect`, `1000 simultaneous charging sessions`.

## A2. Agregat `TestPlan` (test-jako-kod)

**Korzeń:** `TestPlanId` + `revision`. Odpowiada dokumentowi YAML z §10 (`name`, `environment`, `fleet`, `tests`,
`thresholds`), który żyje w repozytorium klienta.

| Element | Rodzaj | Zawartość |
|---|---|---|
| `TestPlanRevision` | VO | skrót treści dokumentu + odnośnik do commita i ścieżki w repo |
| `EnvironmentSpec` | VO | wersja CPMS, adres środowiska, wersja OCPP, profil bezpieczeństwa |
| `FleetSpecRequest` | VO | `size`, `models` (udziały) |
| `PlannedScenario` | encja (1..n) | odnośnik do `ScenarioRevision` + wartości parametrów + liczba ładowarek/sesji |
| `ThresholdSet` | VO | progi całego planu; nadpisują domyślne progi scenariusza |

**Niezmienniki:** każdy `PlannedScenario` wskazuje **istniejącą, opublikowaną i wciąż ważną** rewizję scenariusza ·
wartości parametrów spełniają ograniczenia z `ParameterDefinition` · żądany rozmiar floty w granicach limitu ·
wszystkie typy progów znane · **nieznany klucz w dokumencie jest błędem, nie jest po cichu pomijany** ·
`TestPlanRevision` jest niezmienna (nowa treść = nowa rewizja).

## A3. Zdarzenia i polityki

| Zdarzenie | Kiedy |
|---|---|
| `ScenarioRevisionPublished` | opublikowano nową rewizję |
| `ScenarioDeprecated` | zamknięto okres ważności (bez usuwania) |
| `TestPlanRevisionAccepted` | dokument przeszedł walidację i może być uruchomiony |
| `TestPlanRejected(reasons)` | dokument nie przeszedł walidacji |

| Polityka | Reguła |
|---|---|
| Walidacja przed uruchomieniem | Nieznany scenariusz, nieznany typ progu, zły parametr albo nieznany klucz → `TestPlanRejected`, **żaden** przebieg nie startuje |
| Błąd planu to nie FAIL wydania | `TestPlanRejected` wraca do użytkownika jako błąd konfiguracji, nie jako werdykt o wydaniu (inaczej brama CI blokuje release za literówkę w YAML) |
| Niezmienność referencji | Rewizja scenariusza użyta w jakimkolwiek przebiegu nie jest nigdy usuwana |

---

# B. Wykonanie testu (Test Execution)

**Zdanie-odpowiedzialność:** przeprowadzić przebieg zgodnie z przypiętą rewizją planu, zebrać pomiary i dowód,
wydać **jeden** werdykt i uzasadnić go.

## B1. Agregat `TestRun` (korzeń procesu i werdyktu)

**Korzeń:** `TestRunId`. **Granica:** cykl życia przebiegu, przypięte wejścia, werdykt całości i wskaźniki zbiorcze.
**Nie** zawiera surowych obserwacji.

| Element | Rodzaj | Zawartość |
|---|---|---|
| `ReleaseUnderTest` | VO | wersja CPMS, commit, adres środowiska, identyfikator uruchomienia potoku |
| `PinnedInputs` | VO | `TestPlanRevision` + lista `ScenarioRevision` + `seed` floty + `CpmsEndpoint` |
| `TestRunLifecycle` | VO (maszyna stanów) | `Queued → Provisioning → Running → Evaluating → Completed` oraz `Aborted` i `Errored` |
| `Verdict` | VO | `PASSED` · `FAILED` · `ERRORED` · `ABORTED` + uzasadnienie |
| `RunSummary` | VO | liczba ładowarek, czas trwania, liczba komunikatów OCPP, liczba naruszeń (§11) |
| `RunMeasurement` | VO (0..n) | pomiar o zasięgu **całego przebiegu**: `ocpp_error_rate` i `ocpp_latency_p95` (definicje w B1a) |
| `RunThresholdViolation` | VO (0..n) | naruszenie progu o zasięgu `run`: próg, wartość zmierzona, liczebność próby, zasięg = `TestRunId` |
| `ScenarioVerdictRef` | VO (1..n) | odnośnik do `ScenarioExecution` + jej werdykt |

**Niezmienniki:**
1. Przebieg wskazuje **dokładnie jedną** `TestPlanRevision`, przypiętą w chwili startu i nigdy później niezmienianą.
2. `seed` jest nadawany raz, przy starcie, i zapisany — razem z pkt 1 daje odtwarzalność.
3. Werdykt powstaje **tylko** w przejściu `Evaluating → Completed` i jest **niezmienny**.
4. Werdykt całości nie może być `PASSED`, dopóki choć jedno `ScenarioExecution` nie jest w stanie końcowym.
5. Agregacja werdyktu: „najgorszy wygrywa” — jedno `FAILED` scenariusza albo jedno naruszenie progu na poziomie planu
   oznacza `FAILED` przebiegu.
6. `ERRORED` wyklucza wydanie werdyktu merytorycznego — to informacja o nas, nie o wydaniu (reguła rozgraniczająca
   w B1b).
7. Przebieg zawsze kończy się zwinięciem floty (krok kompensacyjny) — **także** przy `ABORTED` i `ERRORED`.
8. Progi o zasięgu `run` (`max_error_rate`, `max_latency_p95`) ocenia **wyłącznie** `TestRun`, raz, w przejściu
   `Evaluating → Completed`. Żadne `ScenarioExecution` nie wydaje o nich werdyktu.
9. Przekroczenie maksymalnego czasu przebiegu (`TestRun` timeout) → `ERRORED` — platforma nie zdążyła wydać
   werdyktu merytorycznego w budżecie czasu; to nie jest ocena CPMS pod testem. Czwartego stanu
   «nierozstrzygnięty» nie wprowadzamy (rozstrzygnięte 2026-10-13, O-7).

## B1a. Progi o zasięgu przebiegu — definicje (rozstrzygnięte 2026-10-12)

Decyzja właściciela produktu (O-2a, O-2b w [../strategic.md](../strategic.md)). To **nie** jest już propozycja.

| Pojęcie | Definicja operacyjna | Gdzie żyje |
|---|---|---|
| `ErrorRate` (`max_error_rate`) | Licznik: komunikaty OCPP zakończone błędem (`CallError`, `CallTimedOut`, brak odpowiedzi w limicie czasu). **Mianownik: wszystkie komunikaty OCPP wysłane w przebiegu** (`TestRun`) — nie transakcje, nie ładowarki, nie kroki scenariusza. Jedna liczba na przebieg. | `TestRun.RunMeasurement`, nazwa metryki `ocpp_error_rate` |
| `Latency p95` (`max_latency_p95`) | 95. percentyl czasu odpowiedzi OCPP, policzony **z jednej, wspólnej próby obejmującej wszystkie `ScenarioExecution` przebiegu**. Nie jest to średnia ani maksimum percentyli scenariuszy. | `TestRun.RunMeasurement`, nazwa metryki `ocpp_latency_p95` |
| `Measurement` o zasięgu `run` | Zawsze nosi: wartość, jednostkę, rodzaj statystyki, **liczebność próby** i zasięg = `TestRunId`. | `TestRun` |

**Dlaczego to jest w `TestRun`, a nie w `ScenarioExecution` (korekta modelu).** Wcześniejsza wersja tego pliku
zostawiała zasięg obu progów otwarty i trzymała pomiary wyłącznie w `ScenarioExecution` (B2). Przy zasięgu `run`
to nie wystarcza: percentyla nie wolno średniować, a udziału nie wolno uśredniać po podzbiorach o różnej liczebności,
więc oba progi wymagają **jednej próby na poziomie przebiegu**. Pomiary scenariusza zostają, ale zmieniają rolę —
są materiałem diagnostycznym i wkładem do próby przebiegu, nie podstawą werdyktu o progu.

**Konsekwencja dla „API latency” vs „OCPP latency” (§8, glossary).** To wciąż dwie różne metryki. Rozstrzygnięcie
dotyczy `max_latency_p95` liczonego z **OCPP latency**; `Measurement` nadal nosi `metricName`, więc dołożenie
`api_latency_p95` to nowa nazwana metryka, nie zmiana reguły.

## B1b. `ERRORED` vs `FAILED` — reguła rozgraniczająca (rozstrzygnięte 2026-10-12, uzupełnione 2026-10-13)

Decyzje właściciela produktu (O-1 i O-7 w [../strategic.md](../strategic.md)). `ERRORED` jest **odrębnym stanem
werdyktu**, nie wariantem `FAILED` — i obejmuje także przekroczenie maksymalnego czasu przebiegu.

| Co zawiodło | Werdykt | Uzasadnienie |
|---|---|---|
| **Nasz** komponent: Symulacja floty, Wykonanie testu, magazyn dowodu, infrastruktura przebiegu | `ERRORED` | Nie oceniamy wydania, bo nie wykonaliśmy testu. Blokowanie release za naszą awarię uczy zespoły omijać bramę. |
| Flota nie osiągnęła `Ready` z naszej winy (limit czasu zestawienia, brak pojemności) | `ERRORED` | To samo — brak testu, nie wynik testu. |
| **CPMS pod testem** nieosiągalny, odrzuca połączenie, nie odpowiada w limicie czasu | `FAILED` | Dostępność jest zadaniem CPMS; niedostępność jest obserwacją o wydaniu. |
| CPMS narusza oczekiwanie (`ExpectationOutcome = VIOLATED`) albo przekracza próg | `FAILED` | Regresja lub błąd wydania — to jest zdanie, które produkt sprzedaje. |
| Przekroczony maksymalny czas przebiegu (`TestRun` timeout) | `ERRORED` | Nie zdążyliśmy wydać werdyktu merytorycznego w budżecie czasu — to niewykonanie przebiegu po naszej stronie, nie ocena CPMS. Rozstrzygnięte 2026-10-13 (O-7); czwartego stanu „nierozstrzygnięty” nie wprowadzamy. |
| Ręczne przerwanie przebiegu przez użytkownika | `ABORTED` | Decyzja człowieka, nie obserwacja o wydaniu ani awaria platformy. Szczegóły (kto może przerwać) dalej otwarte → B9. |

**Reguła pierwszeństwa:** jeśli w jednym przebiegu wystąpiła i awaria naszego komponentu, i naruszenie po stronie
CPMS, werdyktem jest `ERRORED`. Nie wydajemy werdyktu merytorycznego z niepełnych danych — `FAILED` musi znaczyć
„sprawdziliśmy i wydanie nie spełnia oczekiwań”, inaczej traci wartość informacyjną.

## B2. Agregat `ScenarioExecution`

**Korzeń:** `ScenarioExecutionId` (w obrębie przebiegu). Osobny agregat, nie encja w `TestRun` — scenariusze biegną
współbieżnie i każdy zapisuje własne pomiary; trzymanie ich pod jednym korzeniem oznaczałoby stałą walkę o wersję
korzenia przebiegu.

| Element | Rodzaj | Zawartość |
|---|---|---|
| `ScenarioRevisionRef` + `ParameterValues` | VO | co dokładnie wykonano |
| `FleetSelectionApplied` | VO (0..n) | rzeczywiście wybrany podzbiór ładowarek per krok (predykat + `seed` + wynik) |
| `StepOutcome` | encja (1..n) | krok, moment wykonania, wynik akcji |
| `ExpectationOutcome` | VO (0..n) | `MET` · `VIOLATED` · `NOT_OBSERVED` + odnośnik do dowodu |
| `Measurement` | VO (0..n) | wartość + jednostka + rodzaj statystyki + liczebność próby + zasięg = `ScenarioExecutionId`. **Diagnostyka i wkład do próby przebiegu** — nie podstawa oceny progów `run` (B1a) |
| `ThresholdViolation` | VO (0..n) | naruszenie progu o zasięgu `scenario` (w MVP: `max_reconnect_time`): próg, wartość zmierzona, zasięg, moment |
| `ScenarioVerdict` | VO | `PASSED` · `FAILED` · `ERRORED` · `ABORTED` |

**Niezmienniki:** pomiar zawsze z jednostką (arytmetyka tylko w zgodnych jednostkach) · **percentyli nie średniujemy**
— `Measurement` typu `p95` nosi jawny zasięg liczenia i liczebność próby; percentyl o zasięgu przebiegu liczy
`TestRun` z jednej wspólnej próby (B1a), a nie `ScenarioExecution` z percentyli cząstkowych · `NOT_OBSERVED` jest
wartością osobną od `VIOLATED` · werdykt scenariusza niezmienny po ustaleniu · każdy `ThresholdViolation` ma odnośnik
do dowodu · `ScenarioExecution` **nie** ocenia progów o zasięgu `run`.

## B3. Dowód poza agregatem

`Evidence` (obserwacje: komunikaty, przejścia stanów, wstrzyknięte awarie) **nie jest** częścią żadnego agregatu —
to dopisywalny magazyn wiązany `CorrelationId`, z własną retencją. Uzasadnienie wprost z CONCEPT.md §11:
8,4 mln komunikatów OCPP w jednym przebiegu. Agregat ładowany do pamięci przy każdej operacji nie może tego nosić.
Agregaty trzymają **wskaźniki i odnośniki**, dowód trzyma szczegóły. → O-8 (retencja, kompletność vs próbkowanie).

## B4. Saga `TestRunOrchestration`

Proces z §10 (`git push → … → PASS/FAIL`) jako jawne kroki ze stanem:

```
1. zarezerwuj pojemność (limit współbieżnych ładowarek tenanta)
2. przypnij wejścia (TestPlanRevision, ScenarioRevision, seed)
3. zleć zestawienie floty               → Symulacja floty
4. czekaj na barierę „wszystkie Online” (z limitem czasu → Degraded/Errored)
5. wykonaj scenariusze (kroki w czasie) → Symulacja floty
6. zbierz pomiary i dowód
7. oceń oczekiwania i progi scenariuszy, potem progi o zasięgu przebiegu (B1a) → werdykt
8. opublikuj werdykt                    → Brama potoku CI
K. kompensacja (zawsze, także po błędzie): zwiń flotę, zwolnij pojemność
```

Decyzję „co dalej” podejmuje saga; wykonanie kroków należy do adapterów. Krok K jest bezwarunkowy — porzucona flota
1000 instancji to realny koszt.

## B5. Polityki (reguły werdyktu)

| Polityka | Reguła | Status |
|---|---|---|
| Naruszenie progu o zasięgu `scenario` | Pomiar poza progiem → `ThresholdViolated` → werdykt scenariusza `FAILED` → werdykt przebiegu `FAILED` | §10 |
| Naruszenie progu o zasięgu `run` | `ocpp_error_rate` (mianownik: wszystkie komunikaty OCPP przebiegu) albo `ocpp_latency_p95` (próba z całego przebiegu) poza progiem → `RunThresholdViolated` → werdykt przebiegu `FAILED`, **bez** zmiany werdyktów scenariuszy | **rozstrzygnięte** (O-2a, O-2b) |
| Naruszone oczekiwanie | `ExpectationOutcome = VIOLATED` → `FAILED`; np. „oczekiwano `Accepted`, otrzymano `Rejected`” (§11) | §11 |
| Brak obserwacji | `NOT_OBSERVED` samo z siebie **nie** daje `FAILED` — rozstrzyga oczekiwanie („musiało wystąpić” vs „mogło”) | `[propozycja]` |
| Awaria platformy vs awaria wydania | Awaria **naszego** komponentu (Symulacja floty, Wykonanie testu, infrastruktura) → `ERRORED` (nie blokujemy release za naszą awarię). Nieosiągalny albo niezgodny **CPMS pod testem** → `FAILED` (dostępność to jego zadanie). Pełna tabela: B1b | **rozstrzygnięte** (O-1) |
| Błąd planu | Odrzucony plan nie tworzy przebiegu ani werdyktu | A3 |
| Limit czasu przebiegu | Przekroczenie maksymalnego czasu → `ERRORED` z zachowanym częściowym dowodem (werdykt merytoryczny nie powstaje, kompensacja K wykonuje się zawsze) | **rozstrzygnięte** (O-7) |
| Jednorazowość werdyktu | Werdykt publikowany dokładnie raz; ponowienie publikacji jest idempotentne | wymóg bramy CI |
| Odtwarzalność | Ten sam `TestPlanRevision` + ten sam `seed` → ten sam wybór podzbiorów i ta sama kolejność kroków | `[propozycja]` → O-10 |
| Pierwszeństwo `ERRORED` | `ERRORED` ma pierwszeństwo nad `FAILED`, jeśli w przebiegu zawiódł nasz komponent — nie zgadujemy werdyktu z niepełnych danych. `FAILED` jest zarezerwowany dla regresji i błędów CPMS pod testem | **rozstrzygnięte** (O-1) |

Progi jako **nazwane evaluatory z parametrem** (analogia do archetypu Pricing): nowa wartość progu to dane,
nowy *sposób* liczenia (np. `max_latency_p99`) to nowy typ. Żaden próg nie trafia do instrukcji warunkowej w kodzie.

## B6. Zdarzenia domenowe

`TestRunRequested` · `TestRunStarted` · `FleetRequested` · `FleetReadyForRun` / `FleetDegradedForRun` ·
`ScenarioExecutionStarted` · `StepExecuted` · `ExpectationViolated` · `ThresholdViolated` ·
`ScenarioExecutionCompleted(verdict)` · `EvidenceCollected(correlationId, ref)` · `RunThresholdViolated` ·
`TestRunEvaluated` ·
**`TestRunCompleted(verdict)`** (język publiczny dla Bramy potoku CI) · `TestRunErrored(reason)` ·
`TestRunAborted(by, reason)`.

## B7. Read modele (CQRS uzasadnione)

- **Karta wydania** (§11): werdykt, liczba ładowarek, czas trwania, liczba komunikatów, lista failures z liczbami.
- **Trzy wskaźniki** `Conformance` / `Reliability` / `Performance` jako projekcja po kategorii oczekiwania — **poza**
  werdyktem, dopóki O-6 nie zostanie rozstrzygnięte.
- **Szczegół awarii** (§11 drill-down): linia czasu jednej ładowarki z „oczekiwano vs otrzymano”.
- **Historia wydań**: werdykty kolejnych wydań (fundament pod przyszłe wykrywanie regresji, §5 i §7 — **nie w MVP**).

Wzorce dostępu zapisu (punktowe zmiany stanu, ocena progów) i odczytu (agregacje po milionach obserwacji) są
rozbieżne na tyle, że rozdzielenie modeli nie jest tu zapasem.

## B8. Czego te konteksty świadomie nie mają

Linii odniesienia i wykrywania regresji (§5, §7), analizy przyczyny (§13), generowania scenariuszy (§13), macierzy
firmware (§4), raportu zgodności z OCA (§5), szukania punktu załamania (§8), losowania eksperymentów chaosu (§9),
własnych scenariuszy pisanych przez klienta (→ O-9), harmonogramów i kolejek przebiegów.

## B9. Otwarte pytania (lokalne)
- [ ] Czy dwa przebiegi mogą działać równolegle na tym samym środowisku CPMS? Jeśli tak, niezmiennik unikalności
      `ChargePointId` musi obowiązywać globalnie, a pomiary trzeba przypisać do przebiegu. → właściciel produktu / architekt
- [ ] Czy progi z planu całkowicie **nadpisują** domyślne progi scenariusza, czy się z nimi **sumują** (obowiązuje
      ostrzejszy)? Przyjęłam `[założenie]`: nadpisują. → właściciel produktu
- [ ] Czy przebieg przerywa się po pierwszym `FAILED` scenariusza (fail-fast), czy wykonuje wszystkie? Przyjęłam
      `[założenie]`: wykonuje wszystkie, bo pełny raport jest wartością. → właściciel produktu
- [ ] Czy użytkownik może ręcznie przerwać przebieg i jaki werdykt wtedy zapisujemy? → właściciel produktu
- [ ] Czy „1000 simultaneous charging sessions” to oczekiwanie o **przepustowości** (wszystkie wystartowały w oknie
      X s), czy tylko o poprawności (wszystkie wystartowały)? To zmienia kształt oczekiwania. → właściciel produktu / QA

## B10. Przekazanie
- **Dla:** solution-architect, potem wykonawcy obu kontekstów.
- **Przeczytaj:** sekcję 0 (uzasadnienie granicy), B1–B2 (agregaty i niezmienniki), B5 (reguły werdyktu).
- **Zrób:** zaplanuj magazyn dowodu poza agregatami (B3) i transakcyjną publikację `TestRunCompleted` (outbox);
  rozstrzygnij z właścicielem produktu O-1 i O-2, zanim ktokolwiek zacznie implementować evaluatory progów.
- **NIE rób:** nie łącz `ScenarioDefinition` z `ScenarioExecution` w jedną klasę; nie wkładaj obserwacji do agregatu;
  nie zamieniaj `ERRORED` na `FAILED` „dla uproszczenia”; nie dodawaj linii odniesienia i wykrywania regresji do MVP.
