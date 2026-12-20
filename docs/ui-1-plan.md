# Plan UI-1 – Serwer i historia przebiegów

Etap UI-1 z [roadmap-ui.md](roadmap-ui.md). Cel: każdy przebieg (z CI lub ręczny) trafia do historii, a
konsola pokazuje listę przebiegów i trendy między wydaniami CPMS. Punkt wyjścia: `report.Result`
(`run_id`, `target_version`, `status`, `categories`, `metrics`, `labels`) i porównanie z
`internal/report/compare.go`.

## A – Dane

1. **Wynik z kontekstem.** Etykiety w `Result.Labels`: `branch`, `commit`, `source` (`ci`/`manual`),
   `ci_url`, `suite`. Flaga `evtest run --label k=v` (powtarzalna); GitHub Action ustawia je sama ze
   zmiennych `GITHUB_*`. Pole `schema_version` w `result.json`, żeby serwer czytał też starsze pliki.
2. **Pakiet `internal/store`.** Interfejs `Store` (`SaveRun`, `GetRun`, `ListRuns(filter)`,
   `Trends(filter)`), implementacja SQLite przez `modernc.org/sqlite` (czyste Go, bez CGO – binarka i
   obraz Dockera pozostają jednym plikiem), migracje SQL osadzone przez `embed`.
3. **Schemat.** `runs` (id, nazwa, cel, wersja CPMS, protokół, status, start, czas, ładowarki, p95,
   error rate, etykiety JSON, pełny `result.json`), `scenario_results` (przebieg, scenariusz, kategoria,
   status, czas), `category_scores`. Indeksy: cel, wersja, status, `started_at`, gałąź. Testy na
   tymczasowej bazie.

## B – Serwer i API

4. **`evtest server`.** Flagi `--addr`, `--db`, `--data-dir`; `net/http` ze standardowej biblioteki
   (routing Go 1.22+), bez frameworka; `/healthz` z wersją; logi JSON.
5. **REST API v1.**
   - `POST /api/v1/runs` – przyjmuje `result.json`; walidacja (wymagane pola, statusy z listy, limit
     rozmiaru); idempotentne po `run_id`.
   - `GET /api/v1/runs` – filtry: cel, wersja, status, gałąź, źródło, zakres dat; stronicowanie.
   - `GET /api/v1/runs/{id}` – szczegóły przebiegu.
   - `GET /api/v1/runs/{id}/compare/{baseId}` – na bazie `report.Compare`.
   - `GET /api/v1/trends` – p95, error rate, czas reconnectu, wynik per kategoria, w podziale na
     wersję CPMS lub dzień.
6. **Uwierzytelnienie uploadu.** Token `Authorization: Bearer` ze zmiennej środowiskowej serwera
   (`EVTEST_UPLOAD_TOKEN`), nigdy w repozytorium. Odczyt na razie bez logowania (OIDC i role to UI-5),
   z opcjonalnym `--read-token`.

## C – Zasilanie z CI

7. **`evtest run --upload <url>`.** Po teście wysyła `result.json` (token z `EVTEST_UPLOAD_TOKEN`).
   Błąd wysyłki nie zmienia kodu wyjścia testu, tylko daje ostrzeżenie; 3 ponowienia z rosnącym
   odstępem.
8. **`evtest upload <result.json…>`.** Wysyłka istniejących wyników, np. artefaktów starych przebiegów.
9. **GitHub Action.** Wejścia `upload-url` i `upload-token` (z secretu), opis w [ci.md](ci.md).

## D – Frontend

10. **Szkielet.** Pliki statyczne osadzone w binarce przez `embed`, jasny motyw z makiety (UI-0).
    Decyzja: React + Vite (build w CI) albo lekki vanilla JS bez bundlera – rekomendacja: zacząć bez
    bundlera, żeby instalacja i build pozostały proste.
11. **Ekran Historia** (jak w makiecie): statystyki w nagłówku, wykres p95 per przebieg z progiem,
    tabela przebiegów z filtrami i wyszukiwaniem, zaznaczenie dwóch przebiegów → „Porównaj”, wykres
    trendów per wersja CPMS.
12. **Prosty widok przebiegu i porównania.** Podsumowanie, kategorie i scenariusze z linkiem do
    `report.html` (pełny widok wyników to UI-2); tabela różnic dwóch przebiegów z `compare`.

## Poza zakresem

Uruchamianie testów z UI (UI-3), podgląd na żywo (UI-4), logowanie i role (UI-5), PostgreSQL
(interfejs `Store` zostawia na niego miejsce).

## Kryteria ukończenia

- Pipeline CI wysyła wynik, który pojawia się w historii z gałęzią i commitem.
- Przebiegi da się filtrować po wersji CPMS i porównać dwa z nich.
- Wykres pokazuje trend p95 i error rate między wydaniami.
- Instalacja to nadal jedna binarka / jeden obraz Docker; testy jednostkowe obejmują store, API i
  upload.

## Kolejność i szacunek

| Krok | Zadania | Szacunek |
|---|---|---|
| A | 1–3 | ok. 2 dni |
| B | 4–6 | 2–3 dni |
| C | 7–9 | ok. 1 dzień |
| D | 10–12 | 3–4 dni |

Po krokach A–C historia działa już przez API, więc frontend można robić równolegle.
