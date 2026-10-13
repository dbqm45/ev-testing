---
artifact: adr
phase: architecture
status: accepted
version: 1
author: tomasz-solution-architect
created: 2026-10-12
updated: 2026-10-12
inputs: [docs/project/02-domain/strategic.md, docs/project/02-domain/context-map.md, docs/project/02-domain/concepts/virtual-charger-fleet.md, docs/CONCEPT.md, docs/project/04-architecture/stack-decision.md]
---
# 0001. Jeden język dla całej platformy MVP: TypeScript na Node.js LTS, z Symulacją floty jako osobnym procesem

## Kontekst
To najdroższa w odwróceniu decyzja tego etapu: wybór języka i runtime'u przenika każdy plik, każdy test i każdą
kompetencję w zespole. Dotyczy w szczególności kontekstu **Symulacja floty**, który jest najcięższy technicznie:
10–1000 wirtualnych ładowarek, każda z dwiema maszynami stanów (`EvseOperationalState` i `OcppLinkState`), własnymi
licznikami czasu i buforem offline (`virtual-charger-fleet.md` §1–§2).

Ograniczenia, które muszą być spełnione:
1. **Odtwarzalność** — ten sam `TestPlanRevision` plus ten sam `seed` dają ten sam wybór podzbiorów floty i tę samą
   kolejność kroków (`scenario-test-run.md` B1 niezmienniki 1–2, B5 „Odtwarzalność”).
2. **Wierność pomiaru przy wolumenie** — MVP to ≈1,5 tys. komunikatów OCPP na sekundę i ≈1,7 mln na przebieg
   (przeliczenie z CONCEPT.md §11 w `stack-decision.md`). Werdykt opiera się na progach opóźnień, więc **nasz własny
   narzut czasowy jest zagrożeniem dla produktu**, nie detalem wydajności.
3. **Model domenowy wymaga wariantów** — `StepAction`, `Verdict`, `ExpectationOutcome`, `Measurement` (wartość +
   jednostka + rodzaj statystyki + zasięg) oraz wynik metody biznesowej jako „zdarzenie albo odrzucenie z powodem”.
   Model wprost zakazuje flag typu `isOffline`/`isCharging` i setterów stanu.
4. **Kompetencje zespołu i model dostarczania — rozstrzygnięte 2026-10-12** (OA-1, OA-2): zespół zna TypeScript
   i Node.js, a produkt dostarczamy jako SaaS wielonajemny hostowany przez nas (bez on-prem w MVP). Otwarte zostaje
   OA-3 (hosting, budżet, region UE), które nie zmienia wyboru języka, tylko sposób wdrożenia.

Autor konceptu zaproponował Go albo Rust (CONCEPT.md §15). Propozycję oceniłem, nie odrzuciłem z góry.

## Decyzja
Cała platforma MVP powstaje w **TypeScripcie (linia 7.x) na Node.js 24 LTS** (koniec wsparcia 2028-04-30) jako
**modularny monolit** w jednym repozytorium: cztery moduły odpowiadające czterem kontekstom z `context-map.md` plus
moduł `platform` z samymi prymitywami technicznymi (`CorrelationId`, jednostki, `Result`, zegar, PRNG z ziarnem).

Wdrażamy to jako **dwa procesy**: `api-orchestrator` (Projektowanie scenariuszy, Wykonanie testu, Brama potoku CI)
i `fleet-worker` (Symulacja floty, wiele instancji, `[propozycja]` do 250 ładowarek na proces). Oba rozmawiają wyłącznie
przez szew R5/R6 z mapy kontekstów: komendy po HTTP/JSON, telemetria strumieniem partii zdarzeń. Ten podział jest
celowy — jest ścieżką wyjścia z tej decyzji.

Decyzja jest **przyjęta**: OA-1 (kompetencje zespołu) i OA-2 (model dostarczania) potwierdzone 2026-10-12 — zespół zna
TypeScript i Node.js, a produkt to SaaS wielonajemny hostowany przez nas — kompetencje przestają być argumentem za
runner-upem (Python). Jedynym pozostałym sygnałem powrotu jest porażka spike'ów SP-0/SP-1 (kryteria porzucenia niżej);
dotyczy ona krawędzi technicznych (klient OCPP, narzut Symulacji floty), nie całego wyboru języka.

## Rozważane opcje
- **Opcja A — TypeScript na Node.js LTS (wybrana).**
  Zalety: unie dyskryminowane i typy opakowane wyrażają warianty, obiekty wartości i `Result` wprost (ograniczenie 3);
  jednowątkowa pętla zdarzeń z wstrzykiwanym zegarem i jednym PRNG z ziarnem daje odtwarzalność bez własnego
  schedulera (ograniczenie 1); jeden język obsługuje też raport i przyszłą konsolę (CONCEPT.md §11); najlepsze
  pokrycie skillami w repozytorium (`lang-typescript`, `tool-vitest`, `tool-nx`, `fw-react`), co obniża koszt pracy
  agentów; pięć elementów do utrzymania.
  Wady: brak dojrzałej biblioteki klienta OCPP — ramkowanie i korelacja odpowiedzi na `ocpp-rpc` (MIT 2.2.1) plus typy
  generowane ze schematów OCA, szacowany koszt 1–2 tygodnie `[założenie]`; pauzy odśmiecania i opóźnienie pętli
  zdarzeń zagrażają ograniczeniu 2; skalowanie przez procesy, nie wątki; łańcuch dostaw npm.
- **Opcja B — Go (propozycja autora konceptu).**
  Zalety: najmniejszy narzut na komunikat i na instancję, goroutine per ładowarka, jeden statyczny plik wykonywalny,
  najmniejsza powierzchnia zależności; `lorenzodonini/ocpp-go` (MIT) to najpełniejsza otwarta implementacja 1.6.
  Wady: brak typów sumy w języku — `Verdict`, `StepAction`, `Measurement` schodzą do stringów i flag, czyli dokładnie
  do tego, czego model zakazuje; odtwarzalność wymaga własnego schedulera z czasem logicznym, bo kolejność goroutine
  nie jest deterministyczna; `ocpp-go` nie ma commitu od 2025-08-24 przy 122 otwartych zgłoszeniach (stan na
  2026-10-12), więc rzekoma przewaga biblioteczna jest mniejsza, niż wygląda; brak skilla `lang-go` w fabryce
  (dodatkowy koszt); drugi język na raport i konsolę.
- **Opcja C — Python (asyncio) — runner-up.**
  Zalety: `mobilityhouse/ocpp` (MIT, 1048 gwiazdek, push 2026-10-04, 19 otwartych zgłoszeń) to najdojrzalsza
  i najaktywniej utrzymywana otwarta biblioteka OCPP — znosi główną wadę opcji A; jedna pętla zdarzeń, więc
  odtwarzalność jak w A; skille `lang-python` i `tool-pytest` dostępne.
  Wady: największy narzut CPU na komunikat z trzech opcji `[założenie]` — najgorzej dla ograniczenia 2; typy opcjonalne,
  egzekwowane dopiero w CI (mypy), więc ograniczenie 3 jest wymuszane słabiej; drugi język na raport i konsolę.
- **Opcja D — poliglota: symulator w Go, orkiestracja w TypeScripcie.**
  Zalety: każda część w swoim optimum; najlepsze dopasowanie techniczne.
  Wady: dwa toolchainy, dwa potoki, dwa zestawy skilli, kontrakt międzyjęzykowy (gRPC/proto) na szwie, który model
  chce mieć mały i stabilny; przy nieznanym, prawdopodobnie małym zespole to najdroższa opcja w utrzymaniu. Odrzucona
  **na teraz**, zachowana jako ścieżka wyjścia.

Rust odrzucony przed punktacją: brak skilla `lang-rust`, najwyższy koszt nauki, nieuzasadniony przy 1000 instancjach.
Java odrzucona przed punktacją: ciężar operacyjny MVP i cienka podaż bibliotek OCPP `[niezweryfikowane]`.

## Konsekwencje
**Zyskujemy:** jeden język i jeden runtime w czterech kontekstach, raporcie i przyszłej konsoli; model domenowy
wyrażony wprost w typach (warianty, `Result`, jednostki) i sprawdzany w kompilacji, nie w recenzji; odtwarzalność
osiągalną prostymi środkami (wstrzykiwany zegar, jeden PRNG, jednowątkowa pętla); najniższy koszt pracy agentów
spośród kandydatów.

**Tracimy:** gotową bibliotekę klienta OCPP (budujemy adapter sami na bazie ramkowania i schematów) oraz zapas
wydajnościowy, który Go dałoby za darmo — przy skali V3 (10k–100k ładowarek, CONCEPT.md §17) ta decyzja najpewniej
zostanie zrewidowana dla samej Symulacji floty.

**Kompromis nazwany jawnie:** wybieramy **prostotę utrzymania i jakość modelu** zamiast **zapasu wydajnościowego**.
Punkt wrażliwości to wierność pomiaru opóźnień: jeśli nasz narzut skazi pomiar, produkt wydaje fałszywe `FAILED`
i traci sens (strategic.md: produkt sprzedaje werdykt).

**Co trzeba zrobić dalej:**
1. SP-0 (2 dni) — pełna ścieżka 1.6J jednej ładowarki na `ocpp-rpc` plus walidacja schematami OCA; kryterium
   porzucenia: konieczność pisania ramkowania od zera albo niegotowe narzędzia → **nie zmieniamy języka**
   (OA-1 zamyka tę drogę: zespół zna TS/Node, Python to już tylko plan awaryjny spike'owy, nie wybór podstawowy —
   zob. `stack-decision.md` R-2); piszemy własne ramkowanie OCPP w TS/Node za portem `OcppTransport`
   (`adr/0002-izolacja-ocpp-za-portem-wymuszana-w-ci.md`) i wliczamy ten koszt do harmonogramu MVP.
2. SP-1 (3 dni) — pomiar błędu własnego narzutu przy 250 i 500 ładowarkach na proces; kryterium porzucenia: błąd
   > 100 ms (20% budżetu 500 ms) albo opóźnienie pętli p99 > 50 ms → Symulacja floty w Go (opcja D).
3. Zapis dowodu **poza procesem pomiaru** i znaczniki czasu z zegara monotonicznego na krawędzi gniazda.
4. Opóźnienie pętli zdarzeń jako metryka jakości przebiegu: przekroczenie progu daje `ERRORED`, nie `FAILED`.
5. Fitness functions w CI od pierwszego dnia: FF-2 (determinizm po `seed`) i FF-3 (budżet narzutu) — bez nich obie
   kluczowe właściwości tej decyzji zdryfują niezauważone.
6. Szkielet z oficjalnego generatora, nie z pustego katalogu (`stack-decision.md`, sekcja Rekomendacja).

**Potwierdzone przez człowieka 2026-10-12:** OA-1 (kompetencje zespołu — zna TypeScript i Node.js) oraz OA-2 (model
dostarczania — SaaS wielonajemny hostowany przez nas, bez on-prem w MVP). Decyzja ma status `accepted` i nie czeka już
na żadne potwierdzenie kompetencyjne (rejestr: D-011).

**Wciąż otwarte:** OA-3 — hosting, budżet i wymóg regionu UE. Nie blokuje tej decyzji (język i runtime są
niezależne od dostawcy), ale rozstrzygnięcie jest potrzebne przed ADR o wdrożeniu i przed szacowaniem kosztów
przebiegu.
