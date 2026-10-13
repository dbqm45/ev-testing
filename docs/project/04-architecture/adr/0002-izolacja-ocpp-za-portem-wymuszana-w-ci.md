---
artifact: adr
phase: architecture
status: proposed
version: 1
author: tomasz-solution-architect
created: 2026-10-12
updated: 2026-10-12
inputs: [docs/project/02-domain/context-map.md, docs/project/02-domain/concepts/virtual-charger-fleet.md, docs/project/04-architecture/stack-decision.md]
---
# 0002. Izolacja OCPP: port `OcppTransport` z typami generowanymi ze schematów, reguła importu wymuszana w CI

## Kontekst
`context-map.md` R7 stawia wymóg, którego nie da się spełnić dobrą wolą: **import pakietu OCPP występuje wyłącznie
w katalogu adaptera, a kryterium ukończenia izolacji jest sprawdzalne regułą w CI, nie pamięcią agenta**.
Powód jest domenowy: kodek OCPP to subdomena **generyczna** (strategic.md), a jednocześnie jesteśmy wobec standardu
**Conformist** — nie negocjujemy go, więc tym bardziej nie wolno wpuścić jego języka do środka modelu.

Co komplikuje sprawę:
1. **Dwie wersje protokołu za jednym portem** (1.6J i 2.0.1) i **dwa słowniki statusów** nad jednym wewnętrznym
   `EvseOperationalState` (tabela tłumaczeń w `virtual-charger-fleet.md` §2). Mieszanie słowników w domenie jest
   wymienione jako pułapka.
2. **Szczegóły wersji nie są pojęciami domenowymi** — płaski `connectorId` z 1.6 i `seqNo` z 2.0.1 należą do adaptera.
3. **Kierunek wejściowy** — nazwy komunikatów OCPP wchodzą do kontekstu Wykonanie testu jako **dane**
   (`messageName`), nigdy jako zachowanie (R6).
4. Biblioteka protokołu będzie wymieniana: żadna otwarta implementacja w TypeScripcie nie jest dojrzała (ryzyko R-2
   w `stack-decision.md`), a przy skali V3 Symulacja floty może zostać przepisana na inny język.

Decyzja jest kosztowna w odwróceniu, bo dotyczy kształtu granicy, wzdłuż której przebiega cały ruch produktu:
jeśli przecieknie, późniejsze wycofanie oznacza przepisanie maszyn stanów.

## Decyzja
1. **Port domenowy `OcppTransport`** operuje wyłącznie pojęciami domeny (akcja, ładunek jako typ domenowy, wynik
   „odpowiedź albo odrzucenie z powodem”, znacznik czasu monotoniczny). Domena nie wie, że pod spodem jest WebSocket.
2. **Jeden katalog adaptera** per wersja protokołu (`adapters/ocpp16`, `adapters/ocpp201`) jako **jedyne** miejsce,
   w którym wolno importować pakiet protokołu, oraz jedyne miejsce, w którym żyje tabela tłumaczeń stanów i mapowanie
   `Evse`/`Connector` → `connectorId`.
3. **Typy komunikatów generowane ze schematów** Open Charge Alliance w kroku budowania, nie pisane ręcznie; walidacja
   ładunków tymi samymi schematami. Schematy 1.6 to JSON Schema draft-04 — konwertujemy je w buildzie do wersji
   obsługiwanej przez utrzymywany walidator (ryzyko R-4).
4. **Reguła w CI (fitness function FF-1):** import pakietu protokołu spoza katalogów adapterów **psuje build**
   (dependency-cruiser albo strefy `no-restricted-imports` w eslint). Druga reguła: nazwy statusów z wersji protokołu
   (`Preparing`, `Occupied`, `Faulted`…) nie mogą wystąpić w kodzie domeny poza tabelą tłumaczeń.
5. **Ten sam schemat izolacji dla `LinkShaper`**: Toxiproxy i `tc/netem` są adapterami portu, domena zapisuje
   `LinkConditions` **deklarowane** i obserwowany skutek (R8).

## Rozważane opcje
- **Opcja A — port plus adapter z typami generowanymi, reguła w CI (wybrana).**
  Zalety: spełnia wymóg R7 w sposób sprawdzalny; wymiana biblioteki i dodanie wersji protokołu to praca w jednym
  katalogu; typy ze schematów eliminują klasę błędów „literówka w nazwie pola”; walidacja schematem daje darmowe
  wykrywanie naruszeń protokołu po stronie CPMS (`ProtocolViolationObserved`), czyli **kluczowy sygnał zgodności**.
  Wady: krok generowania w buildzie (złożoność narzędziowa); zależność od dostępu do schematów OCA (OA-7); trochę
  pracy mapującej przy każdej nowej akcji.
- **Opcja B — używać typów biblioteki bezpośrednio w domenie, bez portu.**
  Zalety: najszybszy start, zero mapowania.
  Wady: język standardu wchodzi do modelu; dwie wersje protokołu zaczynają się mieszać; wymiana niedojrzałej
  biblioteki (ryzyko R-2) oznacza przepisanie maszyn stanów. Sprzeczne z R7 i z zakazami z `virtual-charger-fleet.md`.
  Odrzucone.
- **Opcja C — osobny mikroserwis „OCPP gateway” jako granica procesowa.**
  Zalety: izolacja wymuszona najmocniej, bo przez sieć; otwiera drogę do napisania go w innym języku.
  Wady: w ścieżce gorącej 1,5 tys. komunikatów/s dodaje skok sieciowy i serializację do pomiaru opóźnień — czyli
  pogarsza dokładnie ten atrybut, który sprzedaje produkt (QA-2); dodaje element do utrzymania (QA-5).
  Odrzucone na MVP; wraca jako naturalny krok, jeśli zadziała sygnał zmiany na Symulację floty w Go.
- **Opcja D — własny kodek od zera, bez biblioteki.**
  Zalety: zero zależności protokołowej, pełna kontrola nad regułą „jedno żądanie naraz”.
  Wady: ramkowanie, korelacja `CallResult`/`CallError` i obsługa limitów czasu to tygodnie pracy w subdomenie
  **generycznej** — dokładnie tam, gdzie nie buduje się przewagi. Odrzucone, ale port sprawia, że pozostaje możliwe,
  gdyby SP-0 wypadł źle.

## Konsekwencje
**Zyskujemy:** wymienialność biblioteki i runtime'u symulatora (to ona czyni odwracalną decyzję z ADR-0001);
jedno miejsce na różnice między 1.6 i 2.0.1; walidację schematem jako źródło obserwacji `ProtocolViolationObserved`;
regułę, której agent nie może „zapomnieć”, bo jest w CI.

**Tracimy:** prostotę — dodatkowa warstwa mapowania i krok generowania typów w buildzie; kilka dni pracy na starcie.

**Co trzeba zrobić dalej:**
1. FF-1 i reguła zakazu słowników statusów w domenie w CI **przed** pierwszym adapterem — reguła dopisana po fakcie
   nigdy nie przechodzi.
2. SP-0 potwierdza, że `ocpp-rpc` zamyka się w adapterze (ramkowanie, korelacja, limity czasu) i że generowanie
   typów ze schematów działa.
3. OA-7 (warunki OCA) **przed** pierwszym commitem schematów; plan awaryjny: pobieranie schematów w kroku budowania
   z poświadczeniami, bez trzymania plików w repozytorium.
4. Testy kontraktowe portu `OcppTransport` wspólne dla obu adapterów — ten sam zestaw oczekiwań, dwa tłumaczenia.
5. Tabela tłumaczeń stanów z `virtual-charger-fleet.md` §2 jako dane w adapterze plus test, że pokrywa wszystkie
   wartości `EvseOperationalState`.
