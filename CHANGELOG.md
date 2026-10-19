# Changelog

Najważniejsze zmiany w `evtest`, od najnowszych. Wersje według [SemVer](https://semver.org/lang/pl/);
wpisy dodaje automatycznie workflow `Release` z tytułów PR w formacie Conventional Commits
([RELEASING.md](RELEASING.md)).

## [0.1.2] - 2026-10-19

### Nowe

- **ci:** add a GitHub Action, Markdown summaries and release artifacts (#13)

## [0.1.1] - 2026-10-19

### Nowe

- add device model reports, security profiles and firmware updates (#12)

## [0.1.0] - 2026-10-19

Pierwsza wersjonowana wersja – obejmuje wszystko, co powstało przed wprowadzeniem wersjonowania.

### Nowe

- **charger:** adapter protokołu i OCPP 2.0.1 obok 1.6J; wybór wersji per test (`target.protocol`), per model (flota mieszana) albo `auto` – wersję negocjuje CPMS (#10)
- **mockcpms:** mock CPMS obsługuje OCPP 1.6J i 2.0.1 (`--protocols`) (#10)
- **scenario:** zdarzenia `command:*` niezależne od wersji OCPP, selektor `protocol`, flaga `--protocol` (#10)
- **release:** automatyczne wersjonowanie (Conventional Commits, tag `vX.Y.Z`, GitHub Release, `evtest version`)
- **run:** zmienne `CPMS_*` przekazywane do Dockera, CPMS na hoście osiągalny przez `host.docker.internal` (#7)
- **steve:** walidacja na prawdziwym CPMS SteVe 3.14.1 w Dockerze (#5)
- **run:** pasek postępu na żywo i uruchamianie jednym poleceniem (`npm run demo`, `npm run smoke`) (#3)
- **evtest:** wirtualna flota ładowarek OCPP 1.6J, scenariusze jako kod, chaos sieci i sprzętu, progi, raporty HTML/JUnit/JSON, `compare`, `capacity`, `matrix`, mock CPMS (#1)

### Poprawione

- **scenario:** `where: idle` nie wybiera ładowarek, które jeszcze kończą sesję (#10)
- **run:** `run.sh` działa w bash 3.2 (macOS) (#4)
