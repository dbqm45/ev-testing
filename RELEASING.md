# Wersjonowanie i wydania

`evtest` ma jeden numer wersji zgodny z [Semantic Versioning 2.0.0](https://semver.org/lang/pl/)
(`MAJOR.MINOR.PATCH`), zapisany w `package.json` i `cmd/evtest/VERSION` (wbudowany w binarkę przez
`go:embed`, pokazuje go `evtest version`). Wydana wersja ma tag git `vX.Y.Z` i
[GitHub Release](https://github.com/dbqm45/ev-testing/releases) z wpisem z `CHANGELOG.md`.

Mechanizm jest taki sam jak w `dbqm45/evdt-service-shipscope`; różnice są na końcu.

## Commity: Conventional Commits

Commity i **tytuły PR** są w formacie [Conventional Commits 1.0.0](https://www.conventionalcommits.org/pl/v1.0.0/).
PR-y są scalane przez squash, więc tytuł PR staje się commitem na `main` i decyduje o następnej wersji.

```
<typ>(<zakres>)!: <opis>

[treść: dlaczego, nie co]

[stopki, np. Refs: #21  albo  BREAKING CHANGE: <co i jak migrować>]
```

- **Opis**: tryb rozkazujący, po angielsku, bez kropki na końcu, maks. 72 znaki.
- **Zakres** (opcjonalnie), jedno słowo – zwykle pakiet: `charger`, `mockcpms`, `scenario`, `fleet`,
  `netfault`, `report`, `steve`, `run`, `deps`, `release`.

| Typ | Kiedy | Wpływ na wersję |
|---|---|---|
| `feat` | nowa funkcja dla użytkownika | MINOR |
| `fix` | poprawka błędu | PATCH |
| `perf` | szybciej, to samo zachowanie | PATCH |
| `refactor`, `test`, `docs`, `style`, `build`, `ci`, `chore`, `revert` | bez zmian widocznych dla użytkownika | brak |
| `!` po typie/zakresie albo stopka `BREAKING CHANGE:` | zmiana niezgodna wstecz (dowolny typ) | MAJOR |

Przykłady:

```
feat(charger): add OCPP 2.1 adapter
fix(mockcpms): accept string transaction ids
feat(scenario)!: rename the protocol selector to ocpp_version
docs: FAQ on choosing the OCPP protocol
```

Kontrola:

- **CI**: workflow `PR title` (`.github/workflows/pr-title.yml`) odrzuca tytuł PR niezgodny z formatem –
  także po edycji tytułu.
- **Lokalnie** (opcjonalnie, raz na klon): `npm run hooks:install` włącza hook `commit-msg` z `.githooks/`.
  Pojedynczy komunikat sprawdzisz przez `npm run lint:commit -- "feat(charger): …"`.

## Który numer (SemVer)

Decyduje **najpoważniejsza** zmiana od ostatniego tagu.

| Zmiana publicznego API | Od 1.0.0 | W 0.y.z (teraz) |
|---|---|---|
| niezgodna wstecz (usunięte/zmienione pole YAML, flaga, komenda, zdarzenie, pole `result.json`, zmienione znaczenie) | MAJOR | MINOR |
| zgodna wstecz nowa funkcja, nowe pole, oznaczenie jako przestarzałe | MINOR | PATCH |
| zgodna wstecz poprawka, łatka bezpieczeństwa, aktualizacja zależności | PATCH | PATCH |
| tylko dokumentacja, testy, CI, refaktoryzacja | bez wydania | bez wydania |

**0.y.z** oznacza, że publiczne API nie jest jeszcze stabilne (reguła 4 SemVer). **1.0.0** wydaje się
świadomie (ręczny PR, `npm run release -- 1.0.0`), gdy zespoły CPMS zaczną na `evtest` polegać w swoich
pipeline'ach. To decyzja człowieka – CI nigdy jej nie podejmuje.

Publiczne API `evtest` to to, na czym opierają się użytkownicy i ich pipeline'y:

- komendy i flagi CLI oraz kody wyjścia (`0` PASS, `1` FAIL, `2` błąd),
- format definicji testu (YAML: `target`, `fleet`, `settings`, `thresholds`, akcje, oczekiwania),
- nazwy i parametry scenariuszy biblioteki, nazwy zestawów, nazwy zdarzeń (`tx_started`, `command:*`…),
- format raportów (`result.json`, `junit.xml`) i metryk Prometheus,
- REST API mock CPMS i API `evtest proxy`,
- zmienne środowiskowe (`CPMS_*`, `EVTEST_*`) i komendy `run.sh` / `npm run`.

Szczegóły wewnętrzne (układ pakietów Go, treść logów, wygląd konsoli i HTML) się nie liczą.

## Jak wersja jest podnoszona (automatycznie)

Po każdym scaleniu do `main` workflow `Release` (`.github/workflows/release.yml`):

1. **Wylicza wersję** (`node scripts/release.js --ci`) z commitów od ostatniego tagu `vX.Y.Z` według
   tabel powyżej.
   - Brak `feat`, `fix`, `perf` i zmian niezgodnych (np. same `docs`, `test`, `ci`, `chore`, `build`,
     `refactor`): brak nowej wersji, nic więcej się nie dzieje.
   - W przeciwnym razie ustawia nową wersję w `package.json` i `cmd/evtest/VERSION` i dodaje wpis na górze
     `CHANGELOG.md` (sekcje *Niezgodne*, *Nowe*, *Poprawione*) z tytułów commitów.
2. **Commituje** to do `main` jako `github-actions[bot]` z komunikatem `chore(release): X.Y.Z`. Push
   tokenem `GITHUB_TOKEN` nie uruchamia innych workflowów, więc commit wydania nie wywołuje kolejnego wydania.
3. **Weryfikuje** ten commit: `gofmt`, `go vet`, `go test -race ./...`, testy skryptów wydania
   i `evtest version` zgodne z wydawaną wersją.
4. **Taguje** `vX.Y.Z` (tag z adnotacją) na commicie wydania – tylko gdy weryfikacja przeszła.
5. **Tworzy GitHub Release** `vX.Y.Z` z wpisem z changelogu (`node scripts/release-notes.js X.Y.Z`).
   Istniejące wydanie zostaje bez zmian; brakujące (np. gdy przebieg padł po otagowaniu) tworzy następny
   przebieg na `main` albo ręczne *Run workflow*.
6. **Publikuje binarki i obraz Dockera** (joby `binaries` i `image`): archiwa dla Linux/macOS/Windows
   dołączone do GitHub Release i obraz `ghcr.io/dbqm45/ev-testing:X.Y.Z` (+ `:X.Y`, `:latest`).

Kilka PR-ów scalonych szybko po sobie: przebiegi czekają w kolejce (`concurrency: release`), więc nigdy nie
wyliczą tej samej wersji dwa razy. Jeśli w trakcie wydania na `main` trafi nowy commit, push commitu wydania
zostanie odrzucony, a przebieg dla nowszego commita wyda wszystko razem.

### Wydanie ręczne

Tylko gdy trzeba nadpisać wyliczony wynik: źle opisany commit, przeredagowany changelog albo **1.0.0**.

1. Na nowej gałęzi od `main`: `npm run release -- --dry-run`, potem `npm run release -- minor` (albo
   `major` / `patch` / `X.Y.Z`).
2. Przejrzyj i popraw wpis w `CHANGELOG.md`.
3. Commit `chore(release): X.Y.Z` i PR z takim samym tytułem.
4. Po scaleniu workflow widzi wersję w `package.json` bez tagu i wydaje ją bez zmian: sprawdza wpis
   `## [X.Y.Z]` w `CHANGELOG.md` (bez niego nic nie jest tagowane), potem robi kroki 3–5.

Pierwsza wersja, **0.1.0**, jest ustawiona właśnie tak: po scaleniu jej PR workflow taguje `v0.1.0`
i tworzy wydanie. Obejmuje wszystko, co powstało przed wprowadzeniem wersjonowania.

Zasady:

- **Wydana wersja nigdy się nie zmienia.** Tagi nie są przesuwane ani usuwane; zepsute wydanie naprawia
  następne.
- **Usuwanie funkcji**: najpierw MINOR, który oznacza ją jako przestarzałą i wskazuje zamiennik; usunięcie
  dopiero w późniejszym MAJOR.

## Wymagania po stronie GitHuba

- *Settings → Actions → General → Workflow permissions*: workflow deklaruje `contents: write` dla jobów,
  które pushują; polityka organizacji ograniczająca `GITHUB_TOKEN` do odczytu blokuje wydanie.
- Reguła ochrony gałęzi `main` zabraniająca bezpośrednich pushy blokuje też commit `chore(release)`;
  pozwól `github-actions[bot]` ją omijać, inaczej wydanie zatrzyma się na kroku 2 z ostrzeżeniem.
- Repozytorium powinno scalać PR-y przez **squash** (tytuł PR = commit na `main`).

## Różnice względem evdt-service-shipscope

- Wersja jest też wbudowana w binarkę Go (`cmd/evtest/VERSION` przez `go:embed`) zamiast w
  `server/package.json`; krok weryfikacji sprawdza `evtest version`.
- Weryfikacja to testy Go (`go test -race`, `gofmt`, `go vet`) zamiast testów Node z Postgresem.
- Jeden changelog, po polsku (`CHANGELOG.md`, sekcje *Niezgodne* / *Nowe* / *Poprawione*), jak reszta
  dokumentacji; commity i tytuły PR są po angielsku.
- Skrypty i ich testy są w `scripts/` i `scripts/test/` (`npm run test:scripts`), bo `npm test` uruchamia
  testy Go.
- Wydanie dodatkowo publikuje binarki (Linux, macOS, Windows; job `binaries`, dołączone do GitHub
  Release z `checksums.txt`) i obraz Dockera `ghcr.io/dbqm45/ev-testing:X.Y.Z`, `:X.Y`, `:latest`
  (job `image`, wymaga uprawnienia `packages: write`) – dla CI bez Go ([docs/ci.md](docs/ci.md)).
