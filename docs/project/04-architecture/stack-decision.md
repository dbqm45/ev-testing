---
artifact: stack-decision
phase: architecture
status: accepted
version: 2
author: tomasz-solution-architect
created: 2026-10-12
updated: 2026-10-12
inputs: [docs/project/02-domain/strategic.md, docs/project/02-domain/context-map.md, docs/CONCEPT.md]
---
# Decyzja o stacku: platforma testowania infrastruktury ładowania EV (MVP)

## TL;DR
- **Stack (potwierdzony, OA-1):** TypeScript 7.x na Node.js 24 LTS — jeden język na cztery konteksty; modularny monolit, dwa procesy: `api-orchestrator` i `fleet-worker`. Zespół zna TS/Node, więc runner-up (Python + `mobilityhouse/ocpp`) jest odrzucony jako wybór podstawowy i zostaje tylko planem awaryjnym spike'ów.
- **Model dostarczania (OA-2):** SaaS **wielonajemny**, hostowany przez nas; wariantu on-prem (runner u klienta) **nie pakujemy w MVP**.
- **Izolacja najemcy (tenant):** `tenant_id NOT NULL` na każdej tabeli właścicielskiej + **RLS PostgreSQL** jako druga bariera (nie schema-per-tenant), prefiks `tenantId/` w kluczach dowodu, `fleet-worker` **jednonajemny na czas przebiegu**, pula współbieżności z limitem per najemca.
- **Dane:** PostgreSQL 18 jako jedyne źródło prawdy (agregaty, niezmienne rewizje, outbox, pomiary, read modele); dowód jako append-only NDJSON w magazynie S3, partycjonowany `tenantId/runId/chargePointId`.
- **Bez brokera i bez Redisa w MVP:** outbox w PostgreSQL zamiast Kafki/Redpandy; telemetria symulator → wykonanie jako strumień partii. Wielonajemność **nie zmienia** tej decyzji ani liczby procesów — dokłada granicę najemcy w ich wnętrzu.
- **Chaos sieciowy:** Toxiproxy jako główny adapter portu `LinkShaper` (podzbiór połączeń bez uprawnień jądra), `tc/netem` jako adapter drugi (pasmo i jitter całej floty).
- **Dlaczego TypeScript:** (1) model żąda wariantów, obiektów wartości z jednostką i wyniku „sukces albo odrzucenie z powodem” — typy sumy wyrażają to wprost, Go nie; (2) jednowątkowa pętla zdarzeń z wstrzykiwanym zegarem i PRNG z ziarnem daje odtwarzalność taniej niż tysiąc goroutine; (3) jeden język i runtime, pięć elementów do utrzymania.
- **Ryzyka czołowe:** własny narzut (pauzy GC, opóźnienie pętli zdarzeń) skazi pomiar `max_latency_p95` i da fałszywy `FAILED` — SP-1 (R-1); brak dojrzałej biblioteki OCPP w TypeScripcie — SP-0 (R-2); wyciek i zakłócenie między najemcami — R-11, R-12 z bramkami FF-7/FF-8.
- **Niewiadome produktowe:** hosting i limit kosztu, retencja dowodu, tożsamość i limity najemcy — **OA-3…OA-11** (OA-1 i OA-2 rozstrzygnięte 2026-10-12, rekomendacja nie jest już warunkowa).

## Czynniki decyzyjne (drivers)
Scenariusze w notacji `źródło → bodziec → artefakt → odpowiedź → miara`; priorytet (ważność, trudność) wg drzewa użyteczności.

| Czynnik | Źródło (wymaganie/ograniczenie) | Waga (1–5) |
|---|---|---|
| **QA-1 Odtwarzalność.** Potok CI uruchamia ten sam `TestPlanRevision` z tym samym `seed` → platforma wykonuje identyczny wybór podzbiorów floty i identyczną kolejność kroków; werdykt z przed 90 dni daje się wyjaśnić, choć definicja scenariusza zmieniła się dwa razy. Miara: hash `FleetSelectionApplied` + kolejności `StepOutcome` identyczny w dwóch przebiegach. (H,H) | strategic.md „Przekazanie”, scenario-test-run.md B1 niezm. 1–2, B5 „Odtwarzalność” | 5 |
| **QA-2 Wolumen i wierność pomiaru.** 1000 wirtualnych ładowarek przez 18 min → ~1,7 mln komunikatów OCPP (≈1,5 tys./s, wyliczenie niżej) → platforma mierzy opóźnienie CPMS z błędem < 20% budżetu progu (100 ms z 500 ms) i raportuje własne opóźnienie pętli zdarzeń p99 < 50 ms; przekroczenie → `ERRORED`, nie `FAILED`. (H,H) | CONCEPT.md §10–§11, context-map.md R6, strategic.md O-1 | 5 |
| **QA-3 Izolacja protokołu i modyfikowalność.** Nowa wersja OCPP albo wymiana biblioteki → zmiana tylko w katalogu adaptera; import pakietu OCPP poza adapterem **psuje build**. Nowy model producenta = wiersz danych, zero zmian w kodzie. (H,H) | context-map.md R7, virtual-charger-fleet.md §4 i „Przekazanie” | 4 |
| **QA-4 Trwałość dowodu i jednorazowość werdyktu.** Restart procesu w trakcie przebiegu → dowód i stan sagi nie znikają; `TestRunCompleted` dociera do potoku dokładnie raz. Miara: test awarii (kill -9 w `Running`) kończy się werdyktem albo `ERRORED`, nigdy ciszą. (H,H) | context-map.md „Gwarancje dostarczenia”, scenario-test-run.md B3–B4 | 4 |
| **QA-5 Koszt operacyjny i prostota.** Jeden zespół, MVP: liczba elementów do utrzymania i monitorowania ≤ 5; flota zawsze zwijana (krok kompensacyjny) — porzucone 1000 instancji to realny koszt. | CONCEPT.md §16, strategic.md (supporting „Zestawienie floty”), scenario-test-run.md B4/K | 4 |
| **QA-6 Przyjazność dla agentów AI.** Cztery bramki (typy, konwencje, popularność w rodzinie języka, aktualna dokumentacja) + istniejące skille `lang-*`/`tool-*` w repozytorium. | arch-tech-selection, kryteria agentowe | 4 |
| **QA-7 Bezpieczeństwo.** Profile bezpieczeństwa OCPP 1 i 2 (Basic Auth, TLS); poświadczenia CPMS tylko przez zmienne środowiskowe lub menedżer sekretów — w modelu `CpmsEndpoint` trzyma **odnośnik**, nigdy wartość. | virtual-charger-fleet.md §3, strategic.md O-13 | 3 |

**Wyliczenie skali (QA-2).** CONCEPT.md §11 podaje 5000 ładowarek, 18 min 32 s (1112 s) i 8,4 mln komunikatów →
7,6 tys. komunikatów/s, czyli ≈1,5 komunikatu na ładowarkę na sekundę. MVP (max 1000 ładowarek, CONCEPT.md §16) →
**≈1,5 tys. komunikatów/s i ≈1,7 mln komunikatów na przebieg**. Dowód przy ~300 B/rekord ≈ 500 MB surowo,
≈50–80 MB po gzipie na przebieg `[założenie]` o rozmiarze rekordu; 50 przebiegów dziennie ≈ 2,5–4 GB/dzień → OA-4.
To **nie** jest skala wymagająca Kafki ani bazy analitycznej; to skala wymagająca dyscypliny w ścieżce gorącej.

## Filtry obowiązkowe
Odrzucają opcję bez punktacji:
1. **Licencje permisywne** (MIT, Apache-2.0, BSD, PostgreSQL) dla wszystkiego, co wchodzi do produktu.
   **Po rozstrzygnięciu OA-2 (SaaS u nas, bez on-prem) filtr czyta się inaczej:** nie dystrybuujemy plików
   wykonywalnych, więc zwykłe copyleft (GPL/LGPL) przestaje samo z siebie dyskwalifikować narzędzie używane
   wyłącznie wewnątrz naszej infrastruktury (np. `steve` jako fałszywy CSMS w testach). **Nadal odpadają AGPL**
   (usługa sieciowa uruchamia obowiązek udostępnienia kodu) **oraz BSL i SSPL** (wprost celują w hosting).
   Wybrany stack i tak jest w całości MIT/Apache-2.0/PostgreSQL, więc ta zmiana nie przestawia żadnego wyboru —
   otwiera tylko katalog narzędzi testowych. Każde takie użycie potwierdza radca prawny (jak w OA-7). `[propozycja]`
2. **Wsparcie w horyzoncie 24 miesięcy** — runtime i baza z datą końca wsparcia po 2028-10 (patrz „Fakty zweryfikowane”).
3. **Start przez zespół bez rekrutacji** — **spełniony** (rozstrzygnięte 2026-10-12, OA-1): zespół zna
   TypeScript/Node.js na produkcji. Rekomendacja nie jest już warunkowa; sygnał zmiany zostaje dla spike'ów SP-0/SP-1.
4. **Dane i hosting w UE** `[propozycja]` — klientami są europejscy CPO/CPMS → OA-3. W MVP nie przetwarzamy danych
   osobowych (identyfikatory `idTag` są syntetyczne); to zmienia się dopiero przy Production Replay (CONCEPT.md §6).
5. **Mierzalność własnego narzutu** — runtime musi udostępniać monotoniczny zegar i metrykę własnego opóźnienia
   (bez tego QA-2 jest niesprawdzalne, a werdykt niewiarygodny).

Odrzucone poza punktacją: **Kafka/Redpanda w MVP** (dwa–trzy elementy infrastruktury więcej, zero korzyści przy
1,5 tys. komunikatów/s; trwałym logiem jest magazyn dowodu, a nie temat w brokerze — licencję Redpandy trzeba będzie
sprawdzić, jeśli kiedyś wróci, `[niezweryfikowane]`), **Redis w MVP** (pulę współbieżności i blokady robi PostgreSQL),
**Rust** (brak skilla `lang-rust`, najwyższy koszt nauki, nieuzasadniony przy 1000 instancjach),
**Kubernetes w MVP** (Docker Compose wystarcza do jednego hosta; K8s wraca przy V3 — CONCEPT.md §17).

## Rozważane opcje
Obszar: język i runtime dla **symulatora floty** oraz **backendu orkiestracji** (plus wynikające z nich wybory bazy,
brokera i narzędzi). Jedna kolumna musi być „nudna”.

| Obszar | **A (nudna): TypeScript / Node.js** | **B: Go** (propozycja autora konceptu, CONCEPT.md §15) | **C: Python** (asyncio) |
|---|---|---|---|
| Symulator (1000 maszyn stanów) | jednowątkowa pętla zdarzeń, ~250 ładowarek na proces `[propozycja]`, 4 procesy na flotę | goroutine per ładowarka, najmniejszy narzut na komunikat i pamięć | pętla asyncio, narzut CPU na komunikat największy z trzech `[założenie]` → SP-1 |
| Backend orkiestracji | ten sam język, ten sam model danych | ten sam język | FastAPI (ten sam język) |
| Biblioteka OCPP | `ocpp-rpc` (MIT) na ramkowanie OCPP-J + typy generowane ze schematów OCA | `lorenzodonini/ocpp-go` (MIT) — najpełniejsza dla 1.6, ale ostatni commit 2025-08-24, 122 otwarte zgłoszenia | `mobilityhouse/ocpp` (MIT) — **najdojrzalsza i aktywna** (push 2026-10-04, 19 otwartych zgłoszeń) |
| Wyrażenie modelu (warianty, VO z jednostką, wynik z powodem) | unie dyskryminowane, typy opakowane (branded), `readonly` — wprost | brak typów sumy → `StepAction`, `Verdict`, `Measurement` schodzą do stringów i flag, czego model zakazuje | `Literal`/`Union` + dataclassy + mypy; typowanie opcjonalne, egzekwowane tylko w CI |
| Konsola i raport (CONCEPT.md §11) | ten sam język (React/Vite albo statyczny raport) | wymaga drugiego języka na front | wymaga drugiego języka na front |
| Baza | PostgreSQL 18 | PostgreSQL 18 | PostgreSQL 18 |
| Broker w MVP | brak (outbox w bazie) | brak (outbox w bazie) | brak (outbox w bazie) |
| Skille w repozytorium | `lang-typescript`, `lang-javascript`, `tool-vitest`, `tool-nx`, `fw-react` | **brak `lang-go`** (koszt: nowy skill) | `lang-python`, `tool-pytest` |

Wariant **D: poliglota** (symulator w Go + orkiestracja w TypeScripcie) rozważony i odrzucony **na teraz**: daje
najlepsze dopasowanie techniczne, ale podwaja toolchain, CI i koszt utrzymania oraz wprowadza kontrakt
międzyjęzykowy (gRPC/proto) tam, gdzie model przewiduje mały, stabilny szew R5/R6. Decyzja o A **zachowuje** ten
wariant jako ścieżkę wyjścia: Symulacja floty jest osobnym procesem za portami, więc da się ją przepisać na Go bez
ruszania pozostałych trzech kontekstów (patrz ADR-0001).

## Macierz oceny
Skala 1–5, suma ważona (maksimum 140). Kryteria i wagi z arch-tech-selection.

| Kryterium (waga) | A: TypeScript/Node | B: Go | C: Python |
|---|---|---|---|
| dopasowanie do czynników QA-1…QA-4 (5) | 4 | 3 | 3 |
| kompetencje zespołu (5) — **rozstrzygnięte 2026-10-12 (OA-1): zespół zna TS/Node na produkcji** | 5 | 2 | 3 |
| dojrzałość ekosystemu, w tym biblioteka OCPP (4) | 3 | 3 | 5 |
| koszt operacyjny i złożoność (4) | 5 | 5 | 4 |
| przyjazność dla agentów AI — cztery bramki + skille (4) | 5 | 2 | 4 |
| uzależnienie i koszt wyjścia (3) | 4 | 4 | 4 |
| bezpieczeństwo (3) | 4 | 5 | 4 |
| **Suma ważona** | **121** | 92 | 106 |

Przeliczenie po OA-1 (było: A 116, B 97, C 111 przy `[założeniu]` o zespole). Odpowiedź właściciela produktu
rozsunęła A i C z 5 na 15 punktów — argumenty poniżej pisałem jeszcze przy remisie i **nadal obowiązują**;
po OA-1 są już tylko wzmocnieniem, nie jedynym rozstrzygnięciem.

Dlaczego A, a nie C:
- **QA-2** — ścieżka gorąca to ramkowanie i serializacja JSON; narzut na komunikat decyduje o tym, czy mierzymy CPMS,
  czy siebie. TypeScript na V8 ma tu zapas, którego Python nie ma `[założenie]` → SP-1 sprawdza oba, nie wierzymy na słowo.
- **QA-3 i model** — model wymaga wariantów i obiektów wartości bez setterów; TypeScript egzekwuje to w kompilacji,
  Python dopiero w CI.
- **jeden język na całość** — raport i konsola (§11) w Pythonie wymagałyby drugiego języka, co psuje QA-5.
- Jedyna realna przewaga C — dojrzała biblioteka — dotyczy **subdomeny generycznej za ACL-em** (strategic.md: „Kodek
  OCPP — generic”). Dlatego waży mniej, niż wygląda, i jest wprost przedmiotem ryzyka R-2.

Dlaczego nie B, mimo że to propozycja autora konceptu: przewaga Go dotyczy skali V3 (10k–100k), nie MVP (1000).
Dwa fakty przeważyły: brak typów sumy (model schodzi do flag, czego `virtual-charger-fleet.md` zakazuje wprost)
oraz stan biblioteki, która miała być przewagą — `ocpp-go` nie ma commitu od 14 miesięcy przy 122 otwartych zgłoszeniach.

## Fakty zweryfikowane (wersje, wsparcie, licencje — ze źródłami i datą)

| Technologia | Wersja / LTS / koniec wsparcia | Źródło | Sprawdzono |
|---|---|---|---|
| Node.js | 24 „Krypton” LTS, koniec wsparcia **2028-04-30**; 22 LTS do 2027-04-30; 26 wchodzi w LTS 2026-10-28 (koniec 2029-04-30) | `nodejs/Release/schedule.json`, nodejs.org/en/about/previous-releases | 2026-10-12 |
| TypeScript | 7.0.2, Apache-2.0, opublikowana 2026-10-12 — **bardzo świeża linia główna**, gotowość narzędzi do sprawdzenia w SP-0 | `npm view typescript` | 2026-10-12 |
| PostgreSQL | 18.6 (wydanie 18: 2025-09-25), koniec wsparcia **2030-11-14**; licencja PostgreSQL | endoflife.date/api/postgresql.json | 2026-10-12 |
| `ocpp-rpc` (ramkowanie OCPP-J, klient i serwer) | 2.2.1, MIT, ostatnia publikacja 2025-07-17 | `npm view ocpp-rpc` | 2026-10-12 |
| Schematy OCPP 1.6 | oficjalne pliki JSON Schema **draft-04** publikowane przez Open Charge Alliance (dostęp po rejestracji); 28 par żądanie/odpowiedź | wyniki wyszukiwania: openchargealliance.org, ocpp-spec.org/schemas/v1.6 | 2026-10-12 |
| `ajv` / `ajv-draft-04` | ajv 8.20.0 (MIT, 2026-04-24); `ajv-draft-04` 1.0.0 (MIT) — **bez zmian od 2022-04-11** → ryzyko R-4 | `npm view ajv`, `npm view ajv-draft-04` | 2026-10-12 |
| Toxiproxy | MIT, aktywny (push 2026-10-08), 12,4 tys. gwiazdek | api.github.com/repos/Shopify/toxiproxy | 2026-10-12 |
| `lorenzodonini/ocpp-go` | MIT, 376 gwiazdek, **ostatni push 2025-08-24**, 122 otwarte zgłoszenia, nie zarchiwizowane | api.github.com/repos/lorenzodonini/ocpp-go | 2026-10-12 |
| `mobilityhouse/ocpp` (Python) | MIT, 1048 gwiazdek, push 2026-10-04, 19 otwartych zgłoszeń | api.github.com/repos/mobilityhouse/ocpp | 2026-10-12 |
| CitrineOS (CSMS OCPP 2.0.1 w TypeScripcie) | Apache-2.0, push 2026-10-12 — kandydat na **fałszywy CPMS** w testach e2e | api.github.com/repos/citrineos/citrineos-core | 2026-10-12 |
| OpenTelemetry JS API | 1.9.1, Apache-2.0, 2026-10-05 | `npm view @opentelemetry/api` | 2026-10-12 |
| t-digest / HDR Histogram (percentyle strumieniowo) | `tdigest` 0.1.3 MIT (2026-08-26), `hdr-histogram-js` 3.0.1 BSD-2-Clause (2025-06-15) | `npm view` | 2026-10-12 |
| Go (dla opcji B) | 1.27.2 (2026-08-19) i 1.26.9 aktywne; polityka: dwie ostatnie linie | endoflife.date/api/go.json | 2026-10-12 |

Niezweryfikowane i **nieużyte** jako argument: zakres wsparcia OCPP 2.0.1 w `ocpp-go` i w `ocpp-rpc`, licencja Redpandy,
wersje LTS Javy (kandydat odrzucony przed punktacją: ciężar operacyjny i cienka podaż bibliotek OCPP `[niezweryfikowane]`).

## Rekomendacja

| Warstwa | Wybór | Uzasadnienie |
|---|---|---|
| Język i runtime | **TypeScript 7.x na Node.js 24 LTS**, `strict`, zakaz `any` w kodzie domeny | QA-1 (jeden wątek + wstrzykiwany zegar + PRNG z ziarnem), QA-3 (unie dyskryminowane dla `StepAction`, `Verdict`, `Measurement`), QA-6 (cztery bramki, istniejące skille) |
| Styl architektury | **Modularny monolit**: 4 moduły = 4 konteksty + moduł `platform` (tylko prymitywy techniczne: `CorrelationId`, jednostki, `Result`, zegar, PRNG — **żadnych pojęć domenowych**) | arch-quality-attributes: domyślnie najprostszy styl; granice z context-map.md pilnowane testem architektury, nie dobrą wolą |
| Jednostki wdrożenia | 2 procesy: `api-orchestrator` (Projektowanie scenariuszy + Wykonanie testu + Brama CI, wielonajemny) i `fleet-worker` (Symulacja floty, N instancji, **jednonajemny na czas przebiegu**) | Symulacja ma inny profil zasobów i inny rytm (setki zmian/s) oraz musi dać się wymienić na inny język — to jest ścieżka wyjścia wariantu D. Granica najemcy w `fleet-worker`: patrz „Konsekwencja wielonajemności” niżej |
| **Izolacja najemcy (OA-2)** | **`tenant_id NOT NULL` na każdej tabeli właścicielskiej + RLS PostgreSQL** jako druga bariera; **bez** schema-per-tenant i bez bazy per najemca w MVP | Jedna baza i jedna ścieżka migracji (QA-5: ≤5 elementów do utrzymania); RLS chroni przed pominiętym `WHERE` w pojedynczym zapytaniu, czyli przed najbardziej prawdopodobnym błędem. Uzasadnienie i warunki wyjścia: „Konsekwencja wielonajemności” niżej |
| Szew Wykonanie ↔ Symulacja (R5/R6) | komendy: HTTP/JSON (OHS); telemetria: WebSocket ze **partiami** zdarzeń; adapter in-process na potrzeby testów deterministycznych | context-map.md R5/R6: „zdarzenia o dużej częstotliwości są strumieniem, nie pojedynczymi wiadomościami” |
| Baza danych | **PostgreSQL 18** — agregaty, niezmienne `ScenarioRevision`/`TestPlanRevision` (append-only + skrót treści), outbox, `Measurement`, `ThresholdViolation`, read modele; `jsonb` na parametry i `quirks` (cechy jako dane); **klucz logiczny każdej tabeli właścicielskiej zaczyna się od `tenant_id`** | QA-1, QA-4; jedna baza zamiast trzech (QA-5); ograniczenia i transakcje tam, gdzie są niezmienniki; `tenant_id` z przodu indeksu, bo **każde** zapytanie produkcyjne filtruje po najemcy |
| Magazyn dowodu | **append-only NDJSON + gzip w magazynie obiektowym zgodnym z S3** (lokalnie MinIO), partycjonowany **`tenantId/runId/chargePointId`**, indeks w PostgreSQL po `CorrelationId` (w zasięgu najemcy) | scenario-test-run.md B3; partycjonowanie po ładowarce sprawia, że „linia czasu ładowarki” (§11) czyta **jeden plik**; `tenantId` jako pierwszy element prefiksu pozwala nadać politykę dostępu i retencji **per najemca** oraz wyciąć jego dane jednym `delete by prefix` |
| Broker | **brak w MVP.** Outbox w PostgreSQL (z `tenant_id`) + worker publikujący `TestVerdict v1` (idempotentnie, klucz `CorrelationId` + numer) do odbiorcy **tego** najemcy | context-map.md „Gwarancje dostarczenia”; NATS to pierwszy kandydat, gdy pojawi się **drugi** konsument — nie Kafka. Werdykt wraca do potoku CI najemcy, więc adres i poświadczenia odbiorcy są atrybutem najemcy, nie konfiguracją globalną |
| Pula współbieżności | licznik w PostgreSQL + blokada doradcza (archetyp Accounting, nie Availability), **dwa limity: globalny i per najemca** | strategic.md „Pojemność”; flota efemeryczna (werdykt właściciela produktu). Przy globalnym limicie 1–2 przebiegów (OA-8) **jeden najemca wyczerpałby całą pojemność** — bez limitu per najemca wielonajemność znaczy „kto pierwszy, ten jedyny” → OA-10 |
| Kształtowanie łącza (`LinkShaper`) | **Toxiproxy** jako adapter główny: proxy per grupa ładowarek, sterowane HTTP API, bez `NET_ADMIN` → pokrywa `disconnect 30%` i `latency`/`packet_loss` na **podzbiorze**. `tc/netem` jako adapter drugi (pasmo i jitter całej floty, wymaga uprawnień jądra i działa na interfejsie, więc podzbioru nie umie). eBPF poza MVP | CONCEPT.md §15 wymienia oba — to uściślenie podziału pracy między nimi; context-map.md R8 (port, adapter wymienny) |
| OCPP (`OcppTransport`) | port domenowy + **jeden** katalog adaptera: `ocpp-rpc` na ramkowanie i korelację `CallResult`, walidacja oficjalnymi schematami OCA, **typy komunikatów generowane ze schematów**, nie pisane ręcznie. Reguła importu wymuszana w CI | context-map.md R7, ADR-0002 |
| Progi i percentyle | nazwane evaluatory rejestrowane po typie (`max_error_rate`, `max_latency_p95`, `max_reconnect_time`), percentyle liczone strumieniowo (t-digest/HDR) z **jawnym zasięgiem i liczebnością próby** | scenario-test-run.md B5 („żaden próg nie trafia do `if`”), O-2 — zasięg p95 per cały `TestRun` (werdykt właściciela produktu) |
| Obserwowalność | OpenTelemetry (trace + metryki) → Prometheus/Grafana/Loki; `CorrelationId` **i `tenant_id`** jako baggage; **metryka własnego opóźnienia pętli zdarzeń jest sygnałem jakości przebiegu** | CONCEPT.md §12, context-map.md R9, QA-2; `tenant_id` w etykietach jest konieczny, by przypisać zakłócenie do najemcy (R-12), a przy kilku najemcach w MVP nie grozi kardynalnością. **Zakaz:** wartości domenowe najemcy (`idTag`, adres CPMS) nie trafiają do etykiet metryk |
| Testy | Vitest (domena z deterministycznym zegarem), testy kontraktowe portów, e2e przeciw **fałszywemu CPMS** (CitrineOS dla 2.0.1 `[propozycja]`), test obciążeniowy 1000 ładowarek jako fitness function | eng-testing, qa-performance-testing |
| Pakowanie i CI | Docker + Docker Compose; GitHub Actions dla nas (adaptery bramy: GitHub Actions i GitLab CI) | CONCEPT.md §15–§16; K8s dopiero przy V3 |
| Start projektu | oficjalny generator, nie pusty katalog: monorepo pod Nx (`tool-nx` w fabryce) `[propozycja]`, pewność: **nieprzetestowana u nas** — potwierdzić polecenie i wersję przy bootstrapie | arch-tech-selection 9a |

**Fitness functions (w CI, inaczej architektura zdryfuje):** FF-1 reguła importu OCPP tylko w katalogu adaptera
(dependency-cruiser) — build pada; FF-2 test determinizmu: ten sam `seed` → identyczny hash wyboru podzbiorów i kolejności
kroków; FF-3 budżet narzutu: 250 ładowarek na proces, opóźnienie pętli zdarzeń p99 < 50 ms; FF-4 zakaz progu
w instrukcji warunkowej (test architektury na rejestr evaluatorów); FF-5 próba `UPDATE` na tabeli rewizji jest odrzucana
(uprawnienia/reguła w bazie); FF-6 skan zależności (`npm audit`, lockfile); **FF-7 test izolacji najemcy: zapytanie
o wiersz najemcy B w kontekście najemcy A zwraca pustkę, a zapis z cudzym `tenant_id` jest odrzucany** (build pada);
**FF-8 test schematu: każda tabela właścicielska ma `tenant_id NOT NULL`, włączoną politykę RLS i indeks z `tenant_id`
na pierwszej pozycji** — nowa tabela bez tego psuje build.

### Konsekwencja wielonajemności w modelu danych i procesach (OA-2)
SaaS wielonajemny to nie tylko decyzja handlowa — to **niezmiennik** „żaden najemca nie widzi i nie zakłóca danych
ani przebiegu innego najemcy”. Zapisuję go wprost, bo niejawny zostałby pominięty w pierwszej migracji.

**1. `tenant_id` na agregatach i tabelach właścicielskich.** Kolumna `tenant_id NOT NULL` (odnośnik do `Tenant`)
wchodzi na: `ScenarioDefinition`/`ScenarioRevision`, `TestPlan`/`TestPlanRevision`, `TestRun`/`ScenarioExecution`,
`Fleet`/`VirtualCharger`, `CpmsEndpoint`, `Measurement`, `ThresholdViolation`, indeks dowodu, outbox, read modele
i licznik puli współbieżności. Słowniki techniczne (modele producentów, `quirks`, rejestr evaluatorów, schematy OCPP)
**nie** mają `tenant_id` — są wspólne i tylko do odczytu; gdyby najemca miał nadpisywać `quirks`, to osobna decyzja.
Klucze obce wewnątrz najemcy obejmują `tenant_id` w kluczu złożonym, żeby baza nie dopuściła wiersza, który łączy
dwa najemcy. Indeksy: `tenant_id` na pierwszej pozycji, bo nie istnieje produkcyjne zapytanie bez tego filtra.

**2. Dlaczego `tenant_id` + RLS, a nie schema-per-tenant.** Rekomendacja: **jedna baza, jeden schemat, RLS**.
- Schema-per-tenant mnoży ścieżkę migracji przez liczbę najemców i zamienia jedną migrację w pętlę z częściową
  porażką. To uderza prosto w QA-5 (≤5 elementów do utrzymania) i w FF-5 (reguły na tabelach rewizji trzeba by
  utrzymać w N kopiach).
- MVP ma pojedynczych najemców (pilotażowi CPO), więc nie ma problemu „tysiąc schematów w katalogu systemowym”,
  który zwykle wymusza odwrotny wybór.
- RLS daje warstwę, której sam `tenant_id` nie daje: **pomyłka w jednym zapytaniu nie wycieka danych**. Aplikacja
  ustawia najemcę raz na transakcję (`SET LOCAL`), polityki filtrują resztę. To zabezpieczenie przed najczęstszym
  realnym błędem, a nie przed hipotetycznym napastnikiem.
- Warunek poprawności: aplikacja łączy się rolą **niebędącą** właścicielem tabel, bez `BYPASSRLS` i bez superużytkownika,
  a tabele mają wymuszone RLS także dla właściciela. Dokładne klauzule i zachowanie właściciela tabeli potwierdzamy
  testem FF-7 na docelowej wersji PostgreSQL 18, nie z pamięci — `[niezweryfikowane]` do przejścia FF-7.
- **Czego RLS nie załatwia:** wspólnego bufora i puli połączeń (zakłócenie, nie wyciek — patrz punkt 3) ani dowodu
  w magazynie obiektowym (tam izolacja to prefiks `tenantId/` plus polityka dostępu, nie RLS).
- Schema-per-tenant albo osobna baza wracają na żądanie umowne („nasze dane w osobnej bazie”) lub gdy jeden najemca
  zdominuje wolumen — ścieżka wyjścia jest tania właśnie dlatego, że `tenant_id` stoi wszędzie: dane najemcy wyciąga
  się jednym filtrem (→ sygnał zmiany 7, OA-11).

**3. Granica najemcy w procesach — co to zmienia w „bez brokera, jeden proces”.** Liczba procesów i brak brokera
**zostają bez zmian**; dochodzi granica w ich wnętrzu:
- `api-orchestrator` jest **wielonajemny**: najemca jest ustalany z poświadczeń na krawędzi (klucz API potoku CI),
  wędruje jako element kontekstu żądania i jest ustawiany na transakcji bazodanowej. Nie wolno brać go z treści
  żądania — to byłby wybór najemcy przez klienta.
- `fleet-worker` jest **jednonajemny na czas przebiegu**: instancja obsługuje dokładnie jeden `TestRun`, więc
  dokładnie jednego najemcę, i jest zwijana razem z flotą (archetyp efemeryczny, D-007). Dwa powody, pierwszy ważniejszy:
  (a) **wierność pomiaru** — przebieg 1000 ładowarek najemcy A w tym samym procesie co przebieg najemcy B dokłada
  zakłócenie do znaczników czasu B i może dać fałszywy `FAILED`, czyli dokładnie szkodę z pre-mortemu R-1, tylko
  z drugiej przyczyny; (b) poświadczenia CPMS dwóch najemców nie leżą w jednej przestrzeni pamięci.
- Harmonogram przydziela więc **cały proces** do przebiegu (nie ładowarki do dowolnego procesu), a pula
  współbieżności dostaje limit per najemca obok limitu globalnego.
- Worker outboxu jest wielonajemny, ale wysyła werdykt do odbiorcy z danych najemcy; jeden zepsuty odbiorca nie
  może zatrzymać kolejki pozostałych (kolejkowanie i ponawianie per najemca) `[propozycja]`.
- Port `OcppTransport` i ADR-0002 **nie zmieniają się**: najemca nie jest pojęciem protokołu OCPP, nie wchodzi do
  adaptera i nie przecieka do schematów. `tenant_id` żyje w warstwie aplikacji i w nazwie proxy Toxiproxy per flota.

## Platforma i historia operacyjna (MVP)
Wszystkie odpowiedzi są `[propozycja]` do potwierdzenia przy OA-3 (hosting i budżet).

| Oś | Konkretna odpowiedź |
|---|---|
| Podgląd dla każdego PR (i jego ochrona) | `docker compose up` w zadaniu CI + testy e2e przeciw fałszywemu CPMS w kontenerze; brak publicznego środowiska podglądu w MVP (nie ma czego pokazywać poza raportem), więc i nie ma czego chronić |
| Sekrety (gdzie, kto czyta, rotacja) | zmienne środowiskowe hosta i `Secrets` w GitHub Actions; poświadczenia CPMS klienta trzymane jako odnośnik w `CpmsEndpoint`, wartość tylko w menedżerze sekretów, **ścieżka sekretu zawiera najemcę i tylko `fleet-worker` przydzielony do jego przebiegu ją czyta**; klucz API potoku CI jest sekretem najemcy (hash w bazie, wartość pokazana raz); rotacja ręczna, raz na kwartał; w repozytorium wyłącznie `.env.example` |
| Wycofanie (polecenie, czas, zastrzeżenia migracji) | `docker compose up -d --no-deps app:<poprzedni tag>` (poniżej minuty); migracje bazy tylko wstecznie zgodne (dodawanie kolumn, nigdy usuwanie w tym samym wydaniu), bo wycofanie kodu nie wycofuje schematu |
| Co wymaga człowieka | założenie konta u dostawcy, utworzenie i rotacja sekretów, usunięcie bazy lub kubełka dowodu, **założenie i usunięcie najemcy (w MVP ręczne, bez samoobsługowej rejestracji)**, przyjęcie tego dokumentu i ADR-ów |
| Logi dla agenta (tylko odczyt: CLI lub MCP) | CLI: `docker compose logs`, zapytania do Loki przez `logcli`; bez serwera MCP w MVP (koszt kontekstu większy niż zysk przy jednym hoście) |

## Test odporności (adwokat diabła, pre-mortem, nieznane niewiadome)

**Pre-mortem (narracja).** Jest kwiecień 2027. Pierwszy klient wypiął naszą bramę z potoku po trzech tygodniach.
Nie dlatego, że symulator był niewierny — dlatego, że co kilkanaście przebiegów dostawał `FAILED` z naruszeniem
`max_latency_p95`, którego jego zespół nie potrafił odtworzyć żadnym innym narzędziem. Przyczyna: przy 1000 ładowarek
na trzech procesach `fleet-worker` serializacja dowodu i pauzy odśmiecania dodawały kilkadziesiąt milisekund do
**naszych** znaczników czasu. Mierzyliśmy siebie, nie CPMS. Zignorowaliśmy to na starcie, bo 1,5 tys. komunikatów/s
„to nic”, a budżet 500 ms wyglądał na ocean — tyle że błąd nie był losowym szumem, lecz skorelowanym skokiem dokładnie
w momentach, które scenariusze chaosu wywołują celowo (jednoczesny reconnect 1000 instancji). Do tego dowód pisaliśmy
z tego samego procesu, co pomiar, więc im więcej się działo, tym bardziej kłamaliśmy. Klient stracił zaufanie
do werdyktu, a zaufanie do werdyktu **jest** produktem (strategic.md: „produkt sprzedaje werdykt o wydaniu”).

| Ryzyko | Źródło (soczewka / badanie) | Prawdop. | Wpływ | Działanie |
|---|---|---|---|---|
| **R-1** Własny narzut (GC, pętla zdarzeń, serializacja dowodu) skaża pomiar → fałszywy `FAILED` | Pre-mortem | średnie | krytyczny | SP-1; znaczniki z zegara monotonicznego **na krawędzi gniazda**; zapis dowodu w osobnym procesie; limit ładowarek na proces; opóźnienie pętli p99 jako metryka jakości przebiegu → przekroczenie = `ERRORED`, nie `FAILED` (spójne z werdyktem właściciela produktu o O-1) |
| **R-2** Brak dojrzałej biblioteki klienta OCPP w TypeScripcie — ramkowanie, korelacja `CallResult`, reguła „jedno żądanie naraz”, ponawianie po stronie stacji robimy sami (szacunek 1–2 tygodnie, `[założenie]`) | Adwokat diabła | wysokie | średni | SP-0 na `ocpp-rpc` + schematy OCA; zakres MVP to 15 scenariuszy i ~15 akcji, nie cała specyfikacja. **Po OA-1 plan awaryjny jest inny:** przy porażce SP-0 **nie zmieniamy języka** (zespół nie zna Pythona), lecz piszemy ramkowanie OCPP-J sami na `ws` + typy ze schematów (1–2 tygodnie `[założenie]`), posiłkując się implementacją CitrineOS (Apache-2.0) jako wzorem; koszt powyżej 2 tygodni = decyzja zakresowa dla właściciela produktu, nie decyzja architekta |
| **R-3** Toxiproxy przy 1000 proxy/połączeń: nieznana wydajność i limity; nieznane zachowanie przy wymuszaniu błędu uzgadniania TLS | Adwokat diabła | średnie | średni | SP-3; plan awaryjny: proxy per grupa (nie per ładowarka) + `tc/netem` na przestrzeni nazw dla przypadków całej floty |
| **R-4** Schematy OCA 1.6 to JSON Schema draft-04; `ajv-draft-04` bez zmian od 2022 | Nieznane niewiadome | wysokie | niski | konwersja schematów do nowszej wersji w kroku budowania i generowanie z nich typów; walidator jest wtedy zwykłą, utrzymywaną zależnością |
| **R-5** Warunki Open Charge Alliance mogą zabraniać redystrybucji schematów i fragmentów specyfikacji w naszym repozytorium | Nieznane niewiadome | średnie | wysoki | OA-7 przed pierwszym commitem schematów; plan awaryjny: pobieranie schematów w kroku budowania z poświadczeniami, bez trzymania w repozytorium |
| **R-6** Koszt i czas zapisu dowodu (2,5–4 GB/dzień po gzipie) przy nierozstrzygniętej retencji | Pre-mortem + O-8 | wysokie | średni | OA-4; reguła cyklu życia obiektów w kubełku; dowód kompletny dla przebiegów `FAILED`, próbkowany dla `PASSED` `[propozycja]` |
| **R-7** CPMS pod testem bywa w sieci prywatnej klienta, a po OA-2 **nie mamy** runnera u klienta — taki klient jest poza zasięgiem MVP albo musi wystawić nam środowisko testowe (VPN, tunel, publiczny adres z listą dozwolonych IP) | Nieznane niewiadome; **podniesione** po rozstrzygnięciu OA-2 | wysokie | wysoki | Ryzyko **wzrosło**, bo odpadł plan awaryjny: to teraz kryterium kwalifikacji klienta, nie decyzja techniczna. Osiągalność `CpmsEndpoint` sprawdzamy **przed** sprzedażą; architektura nadal toleruje wyjście (`fleet-worker` to osobny proces w Dockerze), ale wersjonowanie, licencjonowanie i telemetria on-prem są poza zakresem MVP (→ sygnał zmiany 1) |
| **R-8** Łańcuch dostaw npm (zależności tranzytowe) | Adwokat diabła | średnie | wysoki | lockfile, FF-6, minimalna lista zależności, ops-supply-chain-security; adapter OCPP ma mieć **jedną** zależność protokołową |
| **R-9** ~~Rekomendacja oparta na założeniu o zespole~~ — **zamknięte 2026-10-12 (OA-1):** zespół zna TypeScript/Node na produkcji | Adwokat diabła | — | — | **Nieaktualne.** Skutek uboczny: skoro runner-up C jest odrzucony, porażka SP-0 **nie oznacza już zmiany języka** — patrz R-2 i sygnał zmiany 2 |
| **R-10** TypeScript 7.x to bardzo świeża linia (publikacja 2026-10-12) — narzędzia mogą nie być gotowe | Badanie (npm, 2026-10-12) | średnie | niski | SP-0 sprawdza zestaw: TS + Vitest + eslint + dependency-cruiser; przy tarciu przypinamy poprzednią linię i zapisujemy to w ADR |
| **R-11** Wyciek danych między najemcami: pominięty `tenant_id` w zapytaniu, read model albo eksport dowodu; rola aplikacji z `BYPASSRLS` lub będąca właścicielem tabel (wtedy RLS milczy) | Adwokat diabła (nowe po OA-2) | średnie | **krytyczny** (koniec sprzedaży do CPO) | FF-7 i FF-8 w CI od pierwszej migracji; `SET LOCAL` na transakcji, nigdy najemca z treści żądania; rola aplikacji bez `BYPASSRLS` i bez własności tabel; prefiks `tenantId/` w dowodzie z polityką dostępu; przegląd każdej nowej tabeli pod FF-8 |
| **R-12** Zakłócenie między najemcami (hałaśliwy sąsiad): przebieg jednego najemcy pogarsza **pomiar** drugiego → fałszywy `FAILED` u klienta, który nic nie zrobił | Pre-mortem (R-1 drugą przyczyną) | średnie | wysoki | `fleet-worker` jednonajemny na czas przebiegu; limit współbieżności per najemca; `tenant_id` w etykietach metryk, by zakłócenie dało się przypisać; przy braku wolnej pojemności przebieg **czeka w kolejce**, nie startuje z uszczuplonym budżetem zasobów |

**Decyzja po teście odporności:** zostajemy przy liderze A i wciągamy R-1…R-12 do rejestru ryzyk.

**Aktualizacja 2026-10-12 (OA-1, OA-2).** Właściciel produktu potwierdził A i **odrzucił runner-upa C (Python +
`mobilityhouse/ocpp`)** — zespół zna TypeScript/Node, więc zmiana języka jako plan awaryjny kosztuje więcej, niż
ratuje. Co z tego wynika dla spike'ów:
- **SP-0 (biblioteka OCPP)** nie ma już wyjścia „przejdź na Python”. Porażka oznacza decyzję zakresową: własne
  ramkowanie OCPP-J (1–2 tygodnie `[założenie]`) albo przesunięcie zakresu MVP. Eskalacja do właściciela produktu.
- **SP-1 (wierność pomiaru)** zachowuje wyjście techniczne: wariant D (Symulacja floty w Go) — i to jedyny
  scenariusz, w którym do projektu wchodzi drugi język. Koszt: skill `lang-go` plus kontrakt na szwie R5/R6.
- Odrzucenie runner-upa **podnosi** wagę SP-0 i SP-1: są teraz jedynym miejscem, gdzie ta decyzja może się jeszcze
  zmienić, i muszą być pierwszymi pozycjami planu.

## Sygnał zmiany decyzji
Wracamy do tego dokumentu, gdy wystąpi **którykolwiek** z sygnałów:
1. ~~OA-1: zespół to inżynierowie Go/Pythona~~ — **zamknięte 2026-10-12**. W zamian: **klient, którego CPMS jest
   nieosiągalny z naszej infrastruktury, okazuje się regułą, a nie wyjątkiem** (R-7) → wraca wariant on-prem
   (runner u klienta) i z nim pełny przegląd tego dokumentu: filtr licencyjny, wersjonowanie, telemetria, dowód.
2. SP-1: błąd pomiaru opóźnienia > 100 ms (20% budżetu 500 ms) albo opóźnienie pętli zdarzeń p99 > 50 ms przy
   250 ładowarkach na proces → Symulacja floty przechodzi na Go (wariant D), reszta zostaje. **To jedyny sygnał,
   który wprowadza drugi język** — po odrzuceniu runner-upa C porażka SP-0 jest decyzją zakresową, nie zmianą stacku.
3. Flota w planie przekracza **2000** ładowarek albo przebiegi równoległe > 3 → sizing, Kubernetes i ponowna ocena B/D.
4. Pojawia się **drugi** konsument zdarzeń telemetrii albo potrzeba odtwarzania strumienia → NATS (nie Kafka) i nowy ADR.
5. Zapytania analityczne po wielu przebiegach (wykrywanie regresji, CONCEPT.md §5 i §7) wchodzą do zakresu →
   baza kolumnowa (ClickHouse albo TimescaleDB, licencje do sprawdzenia) jako **dodatek** do dowodu, nie zamiast.
6. Koszt magazynu dowodu przekracza limit z OA-3 → zmiana retencji albo próbkowania, nie zmiana stacku.
7. Najemca wymaga umownie **fizycznej** izolacji danych (osobna baza albo własna instancja), liczba najemców
   przekracza `[propozycja]` 50 albo jeden najemca przekracza połowę wolumenu → ponowna ocena `tenant_id` + RLS
   wobec schema-per-tenant lub bazy per najemca; nowy ADR (→ OA-11).
8. Pojawia się konsola web z użytkownikami po stronie najemcy (OA-5) → potrzebny model tożsamości, rół i zaproszeń;
   dziś granica najemcy opiera się na kluczu API potoku CI, co dla ludzi nie wystarczy (→ OA-9).

## Ryzyka i eksperymenty (spike)

| Ryzyko | Jak sprawdzimy | Kryterium porzucenia wyboru |
|---|---|---|
| R-2, R-4, R-10 (biblioteka OCPP i narzędzia) | **SP-0, 2 dni:** jedna wirtualna ładowarka 1.6J przechodzi `BootNotification → Authorize → StartTransaction → MeterValues → StopTransaction` przeciw fałszywemu CPMS; walidacja schematami OCA; typy generowane; zestaw TS 7 + Vitest + eslint + dependency-cruiser działa | Pełna ścieżka wymaga pisania ramkowania od zera **albo** zestaw narzędzi nie działa → przechodzimy na C (Python + `mobilityhouse/ocpp`) |
| R-1 (wierność pomiaru) | **SP-1, 3 dni:** 250 i 500 ładowarek na proces, 20 min, znany, wstrzyknięty profil opóźnień (Toxiproxy: 100 ms ± 20 ms); porównujemy zmierzone p95 z wstrzykniętym i zbieramy opóźnienie pętli p99 | Błąd > 100 ms albo opóźnienie pętli p99 > 50 ms → Symulacja floty w Go (wariant D) |
| R-3 (kształtowanie łącza na podzbiorze) | **SP-2, 2 dni:** 1000 połączeń przez Toxiproxy, zerwanie 30% floty i przywrócenie; pomiar czasu reakcji i zużycia zasobów proxy | Toxiproxy nie utrzymuje 1000 połączeń albo nie potrafi zerwać wybranego podzbioru → proxy per grupa + `tc/netem` w przestrzeniach nazw |
| R-11 (izolacja najemcy — klauzule RLS i współpraca z pulą połączeń) | **SP-4, 1 dzień:** na PostgreSQL 18 zakładamy dwóch najemców i sprawdzamy: czy polityka RLS obowiązuje także właściciela tabeli i jak ją wymusić, czy rola aplikacji jest wolna od `BYPASSRLS`, czy `SET LOCAL` przeżywa pulę połączeń aplikacji (i pgbouncera, jeśli wejdzie), oraz jaki jest koszt RLS na gorącej ścieżce zapisu `Measurement` | RLS okazuje się nieszczelny przy naszej puli połączeń albo kosztuje > 10% przepustowości zapisu pomiarów → zostaje `tenant_id` z wymuszeniem w warstwie dostępu do danych (jedno repozytorium, zakaz surowego SQL w CI) **albo** schema-per-tenant; w obu wypadkach nowy ADR |
| Odtwarzalność (QA-1) | **SP-3, 1 dzień:** dwa przebiegi tego samego planu z tym samym `seed` → identyczne hashe wyboru podzbiorów i kolejności kroków | Rozbieżność niewynikająca z CPMS → osobny, jawny scheduler kroków z czasem logicznym (nie `setTimeout`) |

## Skille i persony
- Potrzebne skille — **dostępne w repozytorium:** `lang-typescript`, `lang-javascript`, `tool-vitest`, `tool-nx`,
  `be-database`, `be-api-design`, `be-auth-security` (granica najemcy: klucz API, `SET LOCAL`, RLS),
  `be-messaging-outbox`, `ops-docker`, `ops-ci-cd`, `ops-observability`,
  `ops-linux-networking`, `ops-supply-chain-security`, `dom-ev-charging`, `qa-performance-testing`, `eng-testing`.
- **Do utworzenia:** brak dla wariantu A. Wariant B lub D wymaga `lang-go` (`python3 factory/build.py new-skill …`) —
  to policzony koszt tych opcji. `[propozycja]` skill projektowy na konwencje adaptera OCPP, jeśli po SP-0 okaże się,
  że agenci mylą warstwy (zamiast rozdmuchiwać instrukcje w CLAUDE.md).
- Sugerowany `stack` person realizujących: `[lang-typescript, tool-vitest, be-database, ops-docker, dom-ev-charging]`.

## Otwarte pytania

| # | Pytanie | Dlaczego blokuje | Adresat |
|---|---|---|---|
| OA-1 | Jaki jest zespół MVP: ile osób, jakie języki znają na produkcji, czy jest ktoś z doświadczeniem w sieciach/Linuksie? | Kryterium „kompetencje zespołu” ma wagę 5, a różnica A↔C to 5 punktów — odpowiedź może odwrócić rekomendację. Przyjąłem `[założenie]`: zespół webowy, TypeScript w zasięgu.<br>**- [x] → odpowiedź: zespół zna dobrze **TypeScript/Node.js**. Rekomendacja z ADR-0001 (jeden język, modularny monolit) zostaje **bez zmian**; runner-up C (Python + `mobilityhouse/ocpp`) jest **odrzucony**. Skutek: kryterium kompetencji daje A 5, C 3, B 2 (suma A 121, C 106, B 92), a porażka SP-0 nie jest już zmianą języka, lecz decyzją zakresową.** (rozstrzygnięte 2026-10-12, właściciel produktu) | właściciel produktu |
| OA-2 | Model dostarczania: SaaS u nas, czy runner uruchamiany w infrastrukturze klienta (albo oba)? | R-7: CPMS pod testem często siedzi w sieci prywatnej klienta. Zmienia filtr licencyjny, hosting, sposób dostarczania wersji i to, gdzie żyje dowód. Przyjąłem `[założenie]`: SaaS z opcją runnera.<br>**- [x] → odpowiedź: **SaaS wielonajemny, hostowany przez nas**; wariantu on-prem **nie pakujemy w MVP**. Skutki: `tenant_id` + RLS w PostgreSQL, prefiks `tenantId/` w dowodzie, `fleet-worker` jednonajemny na czas przebiegu, limit współbieżności per najemca, złagodzony filtr licencyjny (AGPL/BSL/SSPL nadal wykluczone), podniesione R-7 jako kryterium kwalifikacji klienta.** (rozstrzygnięte 2026-10-12, właściciel produktu) | właściciel produktu |
| OA-3 | Gdzie hostujemy MVP i jaki jest miesięczny limit kosztu operacyjnego? Czy wymagany jest region UE? | Bez limitu nie da się rozstrzygnąć retencji dowodu, sizingu `fleet-worker` ani wyboru magazynu obiektowego. `[propozycja]`: jeden host kontenerowy + zarządzany PostgreSQL + magazyn S3 w UE. | właściciel produktu |
| OA-4 | Retencja dowodu (uzupełnienie O-8): ile dni, czy dowód `PASSED` próbkujemy, czy trzymamy komplet? | Przy 2,5–4 GB/dzień po gzipie to pozycja kosztowa i wymóg prawny wobec klienta (ile wstecz potrafimy wyjaśnić werdykt). `[propozycja]`: komplet 30 dni dla `FAILED`/`ERRORED`, próbka 7 dni dla `PASSED`. | właściciel produktu |
| OA-5 | Czy MVP potrzebuje konsoli web (CONCEPT.md §11), czy wystarczy werdykt w potoku + raport (HTML/JSON) jako artefakt? | Konsola to osobny front, uwierzytelnianie i cały kontekst, którego mapa kontekstów świadomie nie modeluje. `[propozycja]`: w MVP raport-artefakt, konsola po pierwszym kliencie. | właściciel produktu |
| OA-6 | Kto dostarcza efemeryczne środowisko CPMS pod test — klient w swoim potoku, czy my? | Decyduje, czy w zakresie MVP jest orkiestracja cudzego wdrożenia (duży wzrost zakresu). Przyjąłem `[założenie]`: klient; my dostajemy gotowy `CpmsEndpoint`. | właściciel produktu |
| OA-7 | Czy mamy członkostwo Open Charge Alliance i czy wolno nam trzymać schematy oraz fragmenty specyfikacji w repozytorium (także prywatnym)? | R-5: adapter ma być generowany ze schematów. Zakaz redystrybucji zmienia sposób budowania, nie samą decyzję. | właściciel produktu / radca prawny |
| OA-8 | Ile równoczesnych przebiegów ma obsłużyć MVP (ile razy po 1000 ładowarek naraz)? | Determinuje pulę współbieżności (archetyp Accounting), sizing i koszt. Przyjąłem `[założenie]`: 1–2 równoczesne przebiegi. | właściciel produktu |
| OA-9 | Kto po stronie najemcy korzysta z platformy w MVP: tylko potok CI (klucz API), czy także ludzie — i jeśli ludzie, to jakie mają role (admin, przeglądający) i czy wchodzi logowanie przez dostawcę tożsamości klienta? | Granica najemcy opiera się dziś na kluczu API potoku. Użytkownicy-ludzie dokładają model tożsamości, rół i zaproszeń — osobny zakres, spięty z OA-5 (konsola). `[propozycja]`: w MVP wyłącznie klucz API per najemca, bez kont osobowych. | właściciel produktu |
| OA-10 | Jaki jest limit równoczesnych przebiegów **per najemca** obok limitu globalnego z OA-8, i co robimy przy braku pojemności: kolejka czy odmowa z kodem 429? | Bez limitu per najemca jeden klient zajmuje całą pojemność MVP (globalnie 1–2 przebiegi) i wielonajemność jest pozorna. `[propozycja]`: 1 przebieg per najemca, nadwyżka czeka w kolejce z widocznym czasem oczekiwania. | właściciel produktu |
| OA-11 | Czy któryś klient docelowy wymaga umownie **fizycznej** izolacji danych (osobna baza lub instancja) albo rezydencji w konkretnym kraju? | Rozstrzyga między `tenant_id` + RLS (wybór na MVP) a schema-per-tenant lub bazą per najemca; później migracja jest wykonalna, ale płatna. Spięte z OA-3 (region UE). `[propozycja]`: w MVP jedna baza, wszystkie dane w UE. | właściciel produktu / radca prawny |

## Przekazanie
- **Stan:** dokument **przyjęty** (`accepted`) 2026-10-12 — OA-1 i OA-2 rozstrzygnięte przez właściciela produktu.
  Stack nie jest już warunkowy; warunkowe pozostają tylko wyniki SP-0, SP-1 i SP-4.
- **Dla:** orkiestrator planu oraz persona realizująca MVP (`lang-typescript`); właściciel produktu — OA-3…OA-11.
- **Zadanie:** plan wdrożenia (`05-plan/plan.md`) z SP-0, SP-1, SP-2, SP-3 i **SP-4** jako pierwszymi pozycjami
  (żadnego kodu produkcyjnego przed SP-0 i SP-1) oraz szkielet repozytorium wg `eng-repo-readiness` z fitness
  functions FF-1…**FF-8** w CI od pierwszego dnia. **Pierwsza migracja bazy musi już zawierać `tenant_id` i RLS** —
  dokładanie izolacji najemcy do istniejącego schematu jest wielokrotnie droższe niż postawienie jej na starcie.
- **Przeczytaj:** TL;DR, Rekomendacja wraz z „Konsekwencją wielonajemności”, Test odporności (R-7, R-11, R-12),
  ADR-0001 i ADR-0002.
- **NIE rób:** nie wprowadzaj brokera, Redisa, bazy analitycznej ani Kubernetesa bez sygnału zmiany decyzji;
  nie buduj wariantu on-prem ani samoobsługowej rejestracji najemców (oba poza MVP); nie wpuszczaj `tenant_id`
  do adaptera OCPP (ADR-0002 bez zmian); nie dotykaj granic kontekstów z `02-domain/` (zastrzeżenia → otwarte
  pytanie do architektów domeny).
