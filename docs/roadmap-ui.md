# Roadmapa UI (Web Console)

Cel: przeglądarkowa konsola do uruchamiania testów, śledzenia ich na żywo i analizy wyników
między wydaniami CPMS. Bez zmian w silniku – serwer wywołuje tę samą funkcję
`scenario.Run(ctx, definicja, opcje)` co `evtest run`, a CI dalej używa CLI i definicji YAML.

| Etap | Zakres | Status |
|---|---|---|
| **UI-0 – Makieta** | klikalny prototyp głównych ekranów (lista przebiegów, szczegóły, podgląd na żywo, uruchamianie), walidacja z użytkownikami przed implementacją | planowane |
| **UI-1 – Serwer i historia** | `evtest server` (jeden binarny plik Go z wbudowanym frontendem), baza wyników (SQLite, opcjonalnie PostgreSQL), REST API przebiegów, import `result.json` z CI (`evtest run --upload <url>`), lista przebiegów z filtrami (wersja CPMS, status, gałąź), wykresy trendów między wydaniami (latencja p95, error rate, czas reconnectu, wynik per kategoria) | planowane |
| **UI-2 – Szczegóły przebiegu** | interaktywna wersja `report.html`: karty kategorii, lista awarii, osie czasu ładowarek, filtrowanie i wyszukiwanie po ID ładowarki / correlation ID, przeglądarka surowych ramek OCPP z `--trace`, porównanie dwóch przebiegów w UI (to, co dziś robi `evtest compare`) | planowane |
| **UI-3 – Uruchamianie testów** | wybór definicji (z repo lub zapisanej w bazie), zestawu lub scenariuszy, nadpisanie parametrów (URL i wersja CPMS, liczba ładowarek, progi); przycisk Run / Stop (anulowanie `ctx`, częściowy wynik); kolejka przebiegów z limitem równoległości per cel CPMS; tryby `capacity`, `matrix`, `demo` | planowane |
| **UI-4 – Podgląd na żywo** | strumieniowanie postępu silnika przez SSE/WebSocket: licznik online/offline/charging, heatmapa floty (kafelek per ładowarka w kolorze stanu), wykresy latencji i błędów, oś czasu scenariusza z kolejnymi ✓/✗ | planowane |
| **UI-5 – Bezpieczeństwo i zespół** | logowanie (OIDC/SSO), role (viewer, runner, admin), sekrety serwera dla tokenów API CPMS (nigdy w przeglądarce), akcja `exec` dostępna tylko dla admina lub wyłączona, dziennik audytu (kto uruchomił co i na jakim CPMS) | planowane |
| **UI-6 – Edytor scenariuszy** | wizualne budowanie definicji: wybór scenariuszy z biblioteki, edycja parametrów, akcje przeciągane na oś czasu („at 10s disconnect 30%”), walidacja na bieżąco (`evtest validate`), eksport/import YAML – UI i „tests as code” pozostają zsynchronizowane | planowane |
| **UI-7 – Panel ręcznego chaosu** | działająca flota na środowisku staging sterowana przyciskami: rozłącz X%, dodaj latencję, utrata pakietów, awaria sprzętowa na wybranej ładowarce, start N sesji; przydatne do testów eksploracyjnych i demo dla klientów | planowane |
| **UI-8 – Macierz kompatybilności** | widok wersja CPMS × model/firmware z komórkami ✅/❌/⚠️ prowadzącymi do przebiegów, historia zmian kompatybilności | planowane |
| **UI-9 – Integracja z CI i skala** | uruchamianie pipeline'u CI z UI (np. GitHub Actions `workflow_dispatch`) jako alternatywa dla uruchamiania na serwerze, komentarz z wynikiem w PR, workery dla dużych flot (powiązane z V3 – Fleet Scale) | planowane |

## Kluczowe decyzje

1. **Jeden binarny plik.** Frontend (np. React + biblioteka wykresów) budowany do plików statycznych
   i osadzany w binarce Go (`embed`), więc instalacja to nadal jeden plik / jeden obraz Docker.
2. **YAML pozostaje źródłem prawdy.** UI czyta i zapisuje te same definicje co CI. Nie ma
   formatu „tylko dla UI”.
3. **Gdzie działa flota.** Wirtualne ładowarki działają na serwerze (później na workerach), więc
   serwer musi mieć dostęp sieciowy do testowanego CPMS i zasoby na tysiące połączeń TCP.
4. **Jeden duży test na CPMS naraz.** Równoległe przebiegi na tym samym celu fałszują wyniki –
   kolejka z limitem per cel jest obowiązkowa.
5. **Sekrety po stronie serwera.** Tokeny do API CPMS i dostęp do `exec` nigdy nie trafiają do
   przeglądarki.

## Najbliższe kroki techniczne

1. Makieta głównych ekranów (UI-0) i decyzja o zakresie pierwszej wersji.
2. Model danych przebiegów i REST API na bazie istniejącego `report.Result` (UI-1) – rozpisane na zadania w [ui-1-plan.md](ui-1-plan.md).
3. `evtest run --upload`, żeby wyniki z CI od razu zasilały historię.
4. Zdarzenia postępu silnika jako ustrukturyzowany strumień (dziś to tekst w `Options.Progress`),
   wykorzystywany zarówno przez konsolę, jak i przez podgląd na żywo (UI-4).
5. Rejestr przebiegów z anulowaniem i kolejką (UI-3), dopiero potem edytor i panel chaosu.
