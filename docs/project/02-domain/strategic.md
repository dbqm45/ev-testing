---
artifact: domain
phase: domain
status: proposed
version: 4
author: ewa-ddd-analyst
created: 2026-10-12
updated: 2026-10-13
inputs: [docs/CONCEPT.md]
---
# Domena: podsumowanie (plik docs/project/02-domain/strategic.md)

## TL;DR
- Produkt sprzedaje **werdykt o wydaniu** CPMS, nie symulator OCPP — rdzeń: wierna symulacja ładowarek, deklaratywny scenariusz z awariami, werdykt z dowodem.
- MVP = **4 konteksty**: Projektowanie scenariuszy (core), Wykonanie testu (core), Symulacja floty (core), Brama potoku CI (supporting) — mniej niż diagram §14 CONCEPT.md.
- Z branży EV importujemy tylko sterowanie sprzętem (OCPP); CDR, taryfy, rozliczenia, OCPI są poza modelem.
- Agregaty: `VirtualCharger`+`Fleet` (symulacja), `ScenarioDefinition`+`TestPlan` (definicja), `TestRun`+`ScenarioExecution` (wykonanie), `PublishedVerdict` (brama CI); definicja i wykonanie rozdzielone jako archetyp Product (typ/egzemplarz).
- Rozstrzygnięte 2026-10-12 (właściciel produktu): `ERRORED` odrębny od `FAILED` (O-1), mianownik `max_error_rate` = komunikaty OCPP przebiegu i `p95` per `TestRun` (O-2), flota efemeryczna per przebieg (O-3), `ChargePointId` unikalny w obrębie floty, nie globalnie (O-4), jedna wersja OCPP na flotę (O-5). Blokad nie ma.
- Rozstrzygnięte 2026-10-13 (właściciel produktu): przekroczenie maksymalnego czasu przebiegu daje `ERRORED`, bez czwartego stanu „nierozstrzygnięty” (O-7). Wszystkie pytania blokujące ten artefakt są zamknięte.
- Brak PRD/shape-notes w repo — decyzje nieoparte na CONCEPT.md oznaczone `[założenie]`/`[propozycja]`, z odpowiednikiem w „Otwartych pytaniach”.

## Subdomeny i ocena Cynefin

| Subdomena | Typ | Cynefin → metoda | Uzasadnienie |
|---|---|---|---|
| **Wierność zachowania ładowarki** (state machine, offline, reconnect, quirki modeli) | **core** | Skomplikowana → top-down | Procedura istnieje (specyfikacja OCPP, program certyfikacji OCA), eksperci się zgadzają. Przewagą jest *wierność* odwzorowania, nie sam protokół. |
| **Scenariusz i wstrzykiwanie awarii** (biblioteka, test-jako-kod) | **core** | Skomplikowana → top-down; oracle Złożona → bottom-up | „Nie chciałbym, żeby użytkownik pisał testy od zera” (CONCEPT.md §2) — biblioteka gotowych scenariuszy jest produktem. Ale *co jest poprawnym zachowaniem CPMS pod chaosem* nie jest nigdzie zapisane → probe → sense → respond. |
| **Werdykt i dowód** (PASS/FAIL + „dokładnie dlaczego”) | **core** | Skomplikowana → top-down | To jest zdanie, które produkt sprzedaje (§Pozycjonowanie). Progi są proceduralne; atrybucja przyczyny i regresja (§5, §7) — już nie, więc w MVP zostaje przy progach. |
| **Raportowanie i dashboard** | supporting | Oczywista | Prezentacja gotowego werdyktu; wartość dodana jest w werdykcie, nie w wykresie. |
| **Zestawienie floty i środowiska efemerycznego** (10–1000 instancji) | supporting | Skomplikowana | Wyzwaniem jest skala i koszt, nie reguła biznesowa — model domenowy ma tu zostać mały, a złożoność trafia do infrastruktury. |
| **Integracja z CI (brama potoku)** | supporting (adaptery generic) | Oczywista | Transport (webhook, exit code, check run) jest gotowy i cudzy; nasze jest tylko pojęcie „który release przeszedł”. |
| **Kodek OCPP** (ramki, walidacja, kody błędów) | **generic** | Oczywista | Standard publiczny, royalty-free, istnieją implementacje. Kupujemy/bierzemy bibliotekę i izolujemy ACL-em. |
| **Observability** (OTel, Prometheus, Grafana, Loki) | **generic** | Oczywista | NFR i infrastruktura, nie domena. Z domeną łączy ją jedno pojęcie: `CorrelationId` (§12). |
| **Tenant, konta, rozliczenie samego SaaS** | generic | — | `[założenie]` poza MVP — CONCEPT.md nic o tym nie mówi. |

**Czy DDD ma tu sens?** Tak, ale wąsko. Złożoność istotna leży w trzech miejscach: maszyna stanów ładowarki pomnożona
przez dwie wersje protokołu i stan sieci, odtwarzalność przebiegu (ten sam wynik przy powtórzeniu) oraz definicja
werdyktu. Reszta (skala do 1000 instancji, dashboard, transport do CI) to inżynieria, nie modelowanie — tam KISS.

**Granice wyznaczyłam językiem, nie rzeczownikami.** Decydujące obserwacje:
- „scenario” w CONCEPT.md znaczy raz **definicję** (§2 biblioteka, §3 YAML), raz **wykonanie** (§5 `TC-342`,
  §11 lista failures) → szew między Projektowaniem scenariuszy a Wykonaniem testu.
- „charger” znaczy raz Charge Point, raz EVSE, raz connector (§1 lista cech) → wewnątrz Symulacji floty jednostką
  operacyjną jest **EVSE** (zasada z dom-ev-charging), a `connectorId` z OCPP 1.6 to szczegół wersji protokołu.
- Język statusów (`Available`, `Preparing`, `Charging`) żyje tylko w Symulacji floty. Wykonanie testu mówi
  o pomiarach, oczekiwaniach i progach — nazwy komunikatów OCPP traktuje jako **dane**, nie jako zachowanie.
- Różny rytm zmian i różni aktorzy: scenariusz pisze inżynier QA raz na tydzień, przebieg uruchamia potok CI
  kilkadziesiąt razy dziennie.

## Konteksty i mapa kontekstów
Cztery konteksty MVP, ich odpowiedzialności, relacje, wzorce integracji i kontrakty: **[context-map.md](context-map.md)**.
Model wewnętrzny każdego kontekstu core: [concepts/](concepts/).

| Kontekst | Typ | Zdanie-odpowiedzialność |
|---|---|---|
| Projektowanie scenariuszy | core | Co ma być przetestowane i jaki wynik uznajemy za dobry — w wersjonowanej, niezmiennej formie. |
| Wykonanie testu | core | Czy to wydanie przechodzi i na jakim dowodzie — z odtwarzalnym przebiegiem. |
| Symulacja floty | core | Jak zachowuje się N ładowarek wobec CPMS, także gdy sieć zawodzi. |
| Brama potoku CI | supporting | Dostarczenie werdyktu do potoku raz, idempotentnie, w stabilnym formacie. |

## Archetypy i klasy problemów

| Obszar | Archetyp | Klasa problemu | Konsekwencja dla architektury |
|---|---|---|---|
| Scenariusz: definicja vs wykonanie | **Product** (typ · egzemplarz · pozycja w ofercie) | transformacja + wersjonowanie | `ScenarioDefinition` jako typ z **parametrami jako cechami** (nie kolumnami), `ScenarioExecution` jako egzemplarz śledzony indywidualnie, biblioteka jako `CatalogEntry`. Wycofanie scenariusza **zamyka okres ważności**, nie usuwa rewizji — inaczej stary przebieg przestaje być wyjaśnialny. |
| Model ładowarki vs instancja wirtualna | **Product** | transformacja | `ChargerModelProfile` (vendor, model, firmware, wersja OCPP, liczba EVSE, quirki) jako typ; `VirtualCharger` jako egzemplarz. Nowy model producenta = **dane**, nie nowa klasa (§10: ABB, Alfen, Siemens, Generic-OCPP). **Rozstrzygnięte (O-5, 2026-10-12):** w jednej flocie mogą współistnieć różne modele, ale **tylko w ramach jednej wersji OCPP** — wersja jest polem floty, nie cechą wyłącznie profilu modelu. |
| Pojemność: ile wirtualnych ładowarek naraz | **Accounting** (pula), nie Availability | ograniczenie liczbowe | Klient nie wybiera *konkretnej* ładowarki, tylko ich liczbę → pula współbieżności per tenant, nie kalendarz zasobów. **Rozstrzygnięte (O-3, 2026-10-12):** ładowarki są efemeryczne per `TestRun`, więc obowiązuje Accounting, a **Availability jest wykluczony w MVP**. Wróci dopiero wtedy, gdy pojawią się trwałe, nazwane ładowarki dzielone między przebiegami. |
| Progi i reguły werdyktu | **Pricing** (nazwane kalkulatory) — analogia | transformacja | `max_error_rate`, `max_latency_p95`, `max_reconnect_time` jako **nazwane evaluatory z typem i parametrami**: nowa wartość progu = dane, nowy *sposób* liczenia = nowy typ. Zero progów w `if`-ach. |
| Pomiary (Wh, kWh, ms, %, msg/s, s) | **Quantity** | transformacja | Obiekty wartości z jednostką; arytmetyka tylko w zgodnych jednostkach; **percentyla nie wolno średniować** — p95 wymaga jawnego zasięgu liczenia, a ten jest rozstrzygnięty (O-2b): zasięgiem `max_latency_p95` jest cały `TestRun`. |
| Harmonogram kroków scenariusza (`at: 10s`) | — (świadomie **nie** Planning) | kolejka priorytetowa (następne wymagalne zdarzenie) | W MVP kroki mają absolutne offsety bez zależności, więc sortowanie topologiczne i ścieżka krytyczna są zbędne (YAGNI). Sygnał ostrzegawczy: „simultaneous reconnect” i „1000 simultaneous sessions” to **bariery synchronizacji** — gdy w scenariuszu pojawi się warunek „po tym, jak wszystkie ładowarki osiągną `Charging`”, archetyp **Planning** staje się kandydatem. |
| Wybór podzbioru floty (`disconnect 30%`) | — | próbkowanie deterministyczne (z ziarnem) | Nie jest to problem optymalizacyjny (brak funkcji celu), więc nie General assignment. Ale test w CI musi być **odtwarzalny**, więc wybór podzbioru jest decyzją zapisywaną: `FleetSelection` = predykat + `seed`. `[propozycja]` |
| Maszyna stanów ładowarki (OCPP × stan sieci) | — | jawna maszyna stanów | Dwa słowniki statusów (1.6: 9 wartości, 2.0.1: 5 wartości) nad **jednym** wewnętrznym stanem operacyjnym; tłumaczenie na krawędzi protokołu. Bez tego słowniki wersji się zmieszają (pułapka z dom-ev-charging). |
| „Dlaczego test padł” / regresja względem poprzedniego wydania (§5, §7, §13) | — | **uczciwy brak** | Żaden katalogowy algorytm tego nie pokrywa: to problem wyrocznia + atrybucja przyczyny. Kandydat na nowatorski rdzeń, lewa strona Cynefin, analiza bottom-up. **Poza MVP** — w MVP werdykt opiera się wyłącznie na jawnych oczekiwaniach i progach. |

Pełny skan algorytmiczny (`docs/project/02-domain/algorithms.md`, z cytatami i mapowaniem) nie powstał — tabela wyżej
to wstępne rozpoznanie klas problemów, nie wynik skanu. → otwarte pytanie O-11.

## Słownik
Język wszechobecny (PL + terminy OCPP w oryginale, słowa dwuznaczne i ich rozstrzygnięcie): **[glossary.md](glossary.md)**.

## Otwarte pytania

| # | Pytanie | Dlaczego blokuje | Adresat |
|---|---|---|---|
| O-1 | Awaria **naszej** platformy w trakcie przebiegu: blokuje wydanie (`FAILED`, kod wyjścia 1) czy je przepuszcza (`ERRORED`, kod neutralny)? | Fałszywy FAIL zabija zaufanie do bramy CI; fałszywy PASS zabija sens produktu. Przyjęłam `[propozycja]`: nieosiągalny *nasz* komponent → `ERRORED`; nieosiągalny **CPMS pod testem** → `FAILED` (to jego zadanie być dostępnym).<br>**- [x] → odpowiedź: `ERRORED` jest odrębnym statusem werdyktu, oddzielonym od `FAILED`. `FAILED` oznacza wyłącznie regresję albo błąd CPMS pod testem; awaria naszej platformy (Symulacja floty, Wykonanie testu, infrastruktura) daje `ERRORED` i nie jest oceną wydania.** (rozstrzygnięte 2026-10-12, właściciel produktu) | właściciel produktu |
| O-2 | `max_error_rate: 0.1%` — mianownik: komunikaty OCPP, transakcje, ładowarki czy kroki scenariusza? I jaki jest zasięg `max_latency_p95` (globalnie, per ładowarka, per typ komunikatu)? | Bez tego próg jest nieweryfikowalny, a dwa przebiegi nieporównywalne. §8 wymienia osobno „API latency” i „OCPP latency” — to dwie różne metryki.<br>**- [x] → odpowiedź (O-2a): mianownikiem `max_error_rate` są **wszystkie komunikaty OCPP wysłane w przebiegu** (`TestRun`) — nie transakcje, nie ładowarki, nie kroki scenariusza.** (rozstrzygnięte 2026-10-12, właściciel produktu)<br>**- [x] → odpowiedź (O-2b): `max_latency_p95` liczymy **per cały `TestRun`** — agregat ponad wszystkimi `ScenarioExecution` przebiegu, nie per pojedynczy scenariusz.** (rozstrzygnięte 2026-10-12, właściciel produktu) | właściciel produktu + inżynier QA |
| O-3 | Czy wirtualne ładowarki są **efemeryczne** (tworzone na przebieg i niszczone), czy trwałe i dzielone między przebiegi? | Rozstrzyga archetyp: pula współbieżności (Accounting) vs rezerwacja nazwanych zasobów (Availability) i niezmiennik „jedna ładowarka = jeden właściciel”. Przyjęłam `[założenie]`: efemeryczne.<br>**- [x] → odpowiedź: ładowarki są **efemeryczne** — tworzone i usuwane per `TestRun`, bez puli trwałej ani dzielonej między przebiegami w MVP. Potwierdza to archetyp **Accounting** (pula współbieżności); Availability pozostaje wykluczony.** (rozstrzygnięte 2026-10-12, właściciel produktu) | właściciel produktu |
| O-4 | Czy `ChargePointId` wirtualnych ładowarek musi być unikalny tylko w obrębie floty, czy globalnie w CPMS pod testem (np. dwa równoległe przebiegi na tym samym środowisku)? | Niezmiennik unikalności i ryzyko wzajemnego psucia testów. Przyjęłam `[założenie]`: jedno środowisko efemeryczne = jeden przebieg.<br>**- [x] → odpowiedź: `ChargePointId` jest unikalny **tylko w ramach jednej floty** (`Fleet`), nie globalnie w CPMS pod testem. Niezmiennik unikalności żyje na agregacie `Fleet`; dwa równoległe przebiegi mogą użyć tego samego `ChargePointId`, bo każdy ma własną efemeryczną flotę (O-3).** (rozstrzygnięte 2026-10-12, właściciel produktu) | właściciel produktu / architekt |
| O-5 | Czy flota MVP może mieszać wersje OCPP (1.6 i 2.0.1 naraz) i modele producentów, czy jedna flota = jedna wersja? | Realne sieci są mieszane (dom-ev-charging), ale mieszana flota mnoży warianty werdyktu. Przyjęłam `[założenie]`: MVP = jedna wersja protokołu na flotę, mieszanka modeli dozwolona.<br>**- [x] → odpowiedź: **jedna flota = jedna wersja OCPP** (1.6J albo 2.0.1), bez miksu w MVP. Wersja jest polem floty (`ocppVersion`) ustalanym przy `ProvisionFleet(spec)`; mieszanie modeli producentów (ABB, Alfen, Siemens, Generic-OCPP) w ramach tej samej wersji pozostaje dozwolone.** (rozstrzygnięte 2026-10-12, właściciel produktu) | właściciel produktu |
| O-6 | Czy MVP pokazuje trzy wyniki procentowe (`Conformance` / `Reliability` / `Performance` — §11), czy tylko PASS/FAIL? | Trzy wskaźniki wymagają kategoryzowania każdego oczekiwania i reguły ważenia — to osobny model scoringu. Przyjęłam `[propozycja]`: kategoria jako znacznik na oczekiwaniu, wyniki procentowe jako read model poza werdyktem. | właściciel produktu |
| O-7 | Co się dzieje, gdy przebieg przekroczy maksymalny czas (§11: 18 m 32 s): `ABORTED` z częściowym dowodem i jakim werdyktem? Czy istnieje stan „nierozstrzygnięty”? | Czwarty stan werdyktu zmienia kontrakt bramy CI.<br>**- [x] → odpowiedź: przekroczenie maksymalnego czasu przebiegu daje werdykt `ERRORED`. Timeout traktujemy jak awarię naszej platformy (nie zdążyliśmy wykonać przebiegu w budżecie czasu), w duchu O-1: `ERRORED` ≠ `FAILED`, bo to nie jest ocena CPMS pod testem. Czwartego, odrębnego stanu „nierozstrzygnięty” **nie** wprowadzamy — timeout mapuje się na istniejący `ERRORED`.** (rozstrzygnięte 2026-10-13, właściciel produktu) | właściciel produktu |
| O-8 | Jaka jest wymagana **retencja dowodu** (§11: 8,4 mln komunikatów OCPP na przebieg) i czy dowód musi być kompletny, czy próbkowany? | Decyduje, czy dowód jest w agregacie, w osobnym magazynie, czy próbkowany. Przyjęłam `[propozycja]`: osobny, dopisywalny magazyn dowodu poza agregatem, wiązany `CorrelationId`. | właściciel produktu + architekt |
| O-9 | Czy scenariusze są **tylko** z naszej biblioteki, czy klient pisze własne? Jeśli własne — czy to ten sam język, co `thresholds` z §10? | Decyduje, czy `ScenarioDefinition` jest danymi referencyjnymi, czy artefaktem klienta (i czy potrzebny jest wersjonowany, publiczny schemat języka). Przyjęłam `[założenie]`: MVP = tylko biblioteka + parametry; własne scenariusze po MVP. | właściciel produktu |
| O-10 | Czy wyniki muszą być **odtwarzalne bit w bit** (ten sam `seed` → ten sam wybór podzbioru i te same offsety), czy wystarczy powtarzalność statystyczna? | Determinizm jest wymaganiem modelu (`FleetSelection.seed`, przypięta rewizja planu), nie detalem implementacji; CONCEPT.md go nie wymienia. | właściciel produktu + inżynier QA |
| O-11 | Czy uruchamiamy pełny skan algorytmiczny (`algorithms.md`) dla oracle/regresji przed decyzją o V2? | Dziś to „uczciwy brak”; przy V2 (Differential Testing, §7) stanie się rdzeniem. | orkiestrator / właściciel produktu |
| O-12 | Zakres użycia ekspertów domenowych: czy mamy dostęp do inżyniera CPO/CPMS, który potwierdzi wierność maszyny stanów i quirków modeli? | Cała subdomena „wierność zachowania” stoi na wiedzy eksperckiej; bez potwierdzenia pozostaje `[założenie]` na bazie specyfikacji. | właściciel produktu |
| O-13 | Które profile bezpieczeństwa OCPP obsługuje MVP (1 Basic Auth, 2 TLS+Basic, 3 mTLS)? | `CpmsEndpoint` i scenariusze `TLS handshake failure` (§2) zależą od tego; profil 3 wymaga PKI i zmienia zakres MVP. Przyjęłam `[założenie]`: MVP = profil 1 i 2. | właściciel produktu / architekt |

## Przekazanie
- **Dla:** solution-architect (następny krok) oraz autor wymagań / właściciel produktu (odpowiedzi na O-6
  i O-8…O-13; O-1…O-5 są rozstrzygnięte 2026-10-12, O-7 — 2026-10-13).
- **Przeczytaj:** TL;DR, „Archetypy i klasy problemów”, [context-map.md](context-map.md) (tabela relacji),
  a z [concepts/](concepts/) tylko kontekst, którego dotyczy Twój krok.
- **Zrób:** (architekt) wybierz stos i styl architektury pod trzy twarde ograniczenia modelu: odtwarzalność przebiegu,
  wolumen telemetrii (rzędu milionów komunikatów na przebieg) i izolacja biblioteki OCPP za adapterem.
  (właściciel produktu) kontrakt werdyktu jest domknięty (O-1, O-2, O-7) i zakres floty też (O-3, O-4, O-5);
  kolejne odpowiedzi — O-6 i O-8…O-13 — doprecyzowują zakres MVP i mogą powstawać równolegle z pracą architekta.
- **NIE rób:** nie wybieraj technologii w tym artefakcie (osobny krok, `04-architecture/stack-decision.md`);
  nie dopisuj do modelu MVP Firmware Matrix, Production Replay, Differential Testing, Digital Twin ani warstwy AI
  (§4–§7, §13 — to przyszłe konteksty); nie wciągaj do modelu CDR, taryf ani OCPI; nie modeluj stosu Observability
  jako kontekstu domenowego; nie zmieniaj statusu tego pliku na `accepted` bez decyzji człowieka.
- **Gotowe, gdy:** wszystkie pytania blokujące model domenowy są rozstrzygnięte i wpisane do tego pliku —
  **ten warunek jest spełniony** (O-1…O-5 rozstrzygnięte 2026-10-12, zapisane w `docs/project/decisions.md`
  jako D-004…D-007 oraz D-009 i D-010; O-7 rozstrzygnięte 2026-10-13, zapisane jako D-013) — a decyzje
  o granicach kontekstów mają ADR w `docs/project/04-architecture/adr/`. Pozostałe otwarte pytania
  (O-6, O-8…O-13) **nie blokują** tego artefaktu i nie są kryterium „Gotowe, gdy”: O-6 i O-8…O-10 doprecyzowują
  zakres MVP, O-11…O-13 dotyczą wejść (skan algorytmiczny, dostęp do eksperta, profile bezpieczeństwa) albo V2
  i mogą być rozstrzygane równolegle z pracą architekta.
