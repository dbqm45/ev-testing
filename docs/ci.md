# Integracja z CI

Cel: każda zmiana w CPMS przechodzi przez wirtualną flotę, zanim trafi na produkcję. Wynik widać
w pull requeście (komentarz), w podsumowaniu joba i jako raport do pobrania, a regresja względem
ostatniego wydania zatrzymuje pipeline.

## Zalecany układ

| Kiedy | Test | Po co |
|---|---|---|
| każdy pull request | `smoke` (1–3 min, 20–200 ładowarek) + porównanie z `main` | szybka informacja zwrotna dla autora zmiany |
| merge do `main` / kandydat na wydanie | pełna bramka (np. `examples/release.yaml`: conformance, łączność, chaos, firmware) | decyzja „wydajemy / nie wydajemy”; raport staje się bazą do porównań |
| co noc / przed dużym wydaniem | `evtest capacity`, większa flota, `matrix` | wydajność i zgodność z modelami ładowarek |

CPMS musi być dostępny z runnera CI: tymczasowe środowisko PR-a (docker compose, namespace
w Kubernetesie) albo wspólny staging. Testuj staging, nie produkcję – scenariusze chaos i rotacja
haseł zmieniają stan CPMS.

## GitHub Actions

Akcja z tego repozytorium (`action.yml`) buduje `evtest`, uruchamia test, porównuje z bazą, dodaje
podsumowanie do joba, komentuje PR i zapisuje raport jako artefakt:

```yaml
permissions:
  contents: read
  actions: read          # pobranie raportu bazowego z main
  pull-requests: write   # komentarz z wynikiem

steps:
  - uses: actions/checkout@v4
  - run: docker compose -f deploy/ephemeral.yml up -d --wait   # Twój CPMS
  - uses: dbqm45/ev-testing@v0.1
    with:
      definition: evtest/smoke.yaml
      target-url: ws://localhost:8180/ocpp
      baseline-branch: main
    env:
      CPMS_CP_SECRET: ${{ secrets.CPMS_CP_SECRET }}   # sekrety czytane przez ${...} w YAML
```

Pełny przykład (PR + main): [examples/ci/github-actions.yml](../examples/ci/github-actions.yml).

| Wejście | Domyślnie | Opis |
|---|---|---|
| `definition` | (wymagane) | plik testu w repozytorium |
| `target-url`, `target-version`, `protocol`, `chargers`, `only` | – | nadpisania jak flagi `evtest run`; `target-version` domyślnie SHA commita |
| `baseline-branch` | – | porównanie z ostatnim udanym przebiegiem tego workflow na gałęzi (np. `main`) – raport pobierany z jego artefaktu |
| `baseline` | – | albo ścieżka do własnego `result.json` |
| `tolerance` | `20%` | dopuszczalne pogorszenie metryki |
| `fail-on-regression` | `true` | regresja oznacza czerwony krok |
| `comment` | `true` | komentarz w PR – **jeden na definicję, aktualizowany** przy każdym pushu |
| `comment-key` | ścieżka definicji | rozróżnia komentarze kilku jobów evtest w jednym PR |
| `artifact-name` | `evtest-report` | nazwa artefaktu z `report.html`, `junit.xml`, `result.json`, `summary.md` |
| `mock` | `false` | uruchamia wbudowany mock CPMS na `localhost:9000` (do wypróbowania akcji) |
| `github-token` | `github.token` | token do komentarza i pobrania bazy |

Wyjścia: `status` (`PASS`/`WARN`/`FAIL`/`ERROR`), `regressions`, `report-dir`.

Krok kończy się błędem, gdy test ma status FAIL (kod 1), definicja jest błędna albo CPMS niedostępny
(kod 2), albo – przy `fail-on-regression` – gdy porównanie znalazło regresję.

Uwagi:

- **Wersja akcji**: przypnij tag wydania (`@v0.1.1`) albo SHA commita; nowe wydania evtest pojawiają
  się automatycznie ([RELEASING.md](../RELEASING.md)).
- **Pull requesty z forków** mają token tylko do odczytu – komentarz się nie pojawi (krok zostawi
  ostrzeżenie), podsumowanie joba i artefakt zostają.
- **Pierwszy przebieg** nie ma bazy (brak udanego przebiegu na `main`) – porównanie jest pomijane.
- **Szum na współdzielonych runnerach**: latencja na runnerach GitHub potrafi skakać. Dla bramek
  wydajnościowych używaj własnych runnerów albo większej tolerancji; `fail-on-regression: false`
  zostawia porównanie w komentarzu, ale nie blokuje PR.
- **Prywatne repozytorium evtest**: akcja z prywatnego repozytorium działa tylko w repozytoriach,
  którym udostępniono dostęp (*Settings → Actions → General → Access*).

Repozytorium evtest samo używa tej akcji w swoim CI (job `smoke`, przeciw mockowi).

## Testowanie środowiska z tego repozytorium

Najprostszy start, bez zmian w repozytoriach CPMS: workflow `evtest QA`
([.github/workflows/qa.yml](../.github/workflows/qa.yml)) testuje środowisko QA definicją
[tests/qa-first-run.yaml](../tests/qa-first-run.yaml) – 10 ładowarek `EVTEST-QA-00001…00010`
(producent `EVTEST`, karty `EVTEST-RFID-1/2`), zestaw `smoke`, około minuty. Uruchamia się ręcznie
(*Actions → evtest QA → Run workflow*, z liczbą ładowarek i wersją OCPP) i w dni robocze rano.
Instrukcja krok po kroku, od pierwszej próby z komputera po ten workflow: [first-run.md](first-run.md).

Raz, w *Settings → Secrets and variables → Actions*:

| Nazwa | Rodzaj | Wartość |
|---|---|---|
| `CPMS_QA_URL` | variable | endpoint OCPP na QA, np. `wss://ocpp.qa.firma.com/ocpp` (bez tej zmiennej job jest pomijany) |
| `CPMS_QA_PROTOCOL` | variable, opcjonalnie | `ocpp1.6` (domyślnie), `ocpp2.0.1` albo `auto` |
| `CPMS_QA_SECURITY_PROFILE` | variable, opcjonalnie | `0` (domyślnie), `1` albo `2` |
| `CPMS_QA_CP_SECRET` | secret, opcjonalnie | hasło Basic auth ładowarek (profile 1 i 2) |

Runner musi widzieć endpoint OCPP: przy QA dostępnym tylko w sieci firmowej zmień `runs-on` na
self-hosted runner w tej sieci. Wynik: podsumowanie joba, artefakt `evtest-qa-report`
(`report.html`, `junit.xml`, `result.json`) i porównanie z poprzednim udanym przebiegiem.

## GitLab CI, Jenkins i inne

Każde wydanie publikuje:

- **obraz Dockera** `ghcr.io/dbqm45/ev-testing:X.Y.Z` (oraz `:X.Y` i `:latest`), z `evtest`
  i przykładami w `/examples`;
- **binarki** dla Linux, macOS i Windows (amd64/arm64) w GitHub Release, z `checksums.txt`.

Szablon GitLab (raport bazowy z `main` przez API artefaktów, notatka w merge requeście, raport JUnit
w zakładce testów): [examples/ci/gitlab-ci.yml](../examples/ci/gitlab-ci.yml).

Dowolny inny system to te same kroki:

```bash
evtest run -f evtest/smoke.yaml --target "$CPMS_URL" --target-version "$GIT_SHA" --report-dir evtest-report
evtest summary -baseline baseline.json evtest-report/result.json > evtest-report/summary.md   # Markdown do komentarza
evtest compare -tolerance 20% baseline.json evtest-report/result.json                         # exit 1 przy regresji
```

`junit.xml` czyta każdy system CI (Jenkins JUnit plugin, Azure DevOps, GitLab), `report.html` to
pełny raport z osiami czasu ładowarek.

## `evtest summary`

```bash
evtest summary [-baseline base.json] [-tolerance 20%] [-report-url URL] [-o plik] [-exit-code] result.json
```

Podsumowanie w Markdown: status, liczba ładowarek i wersje OCPP, czasy odpowiedzi, wyniki kategorii,
niezaliczone sprawdzenia z osią czasu ładowarki, tabela porównania z bazą i lista scenariuszy. Zaczyna
się od znacznika `<!-- evtest-summary -->`, po którym integracje znajdują swój poprzedni komentarz.
`-o $GITHUB_STEP_SUMMARY` dopisuje je do podsumowania joba, `-exit-code` kończy się kodem 1 przy
FAIL albo regresji.
