---
task: zamkniecie-o-7-szkielet-repo-ts-node-tdd
status: done
by: maja
started: 2026-10-13 17:10
updated: 2026-10-13 17:37
branch: main
---
# Zamknięcie O-7 + szkielet repo TS/Node (TDD)

## Cel i kryterium „gotowe”
Zamknąć O-7 (werdykt przy timeout TestRun = ERRORED) i postawić pierwszy szkielet repo pod stack-decision.md
(TS/Node, monorepo, dependency-cruiser, CI, testy kontraktowe portów — czerwone). Gotowe = check zielony, lint
czysty, repo ma strukturę + CI + czerwone testy kontraktowe, nic nie zacommitowane.

## Kroki
- [ ] 1. ewa-ddd-analyst: zamknąć O-7 w strategic.md/decisions.md/concepts/scenario-test-run.md
      (timeout → ERRORED, analogicznie do O-1). ← następny
- [ ] 2. backend persona (ola-backend): plan kroku (docs/project/06-delivery/001-szkielet-repo.md, sekcja
      "Plan kroku" PRZED kodem) + monorepo TS/Node + dependency-cruiser + CI (GitHub Actions: lint+test+
      dependency-cruiser) + czerwone testy kontraktowe OcppTransport/LinkShaper (TDD, bez implementacji).
- [ ] 3. Przegląd obu, journal.md, project_record.py check, polish_lint.

## Następna czynność
Zlecić równolegle kroki 1 i 2.

## Ustalenia z rozmowy
- 2026-10-13 — Coordinator przekazał: O-7 rozstrzygnięte jako ERRORED (timeout = awaria platformy, duch O-1).
  Decyzja o starcie szkieletu repo: TAK, teraz.
- 2026-10-13 — TDD obowiązkowy (hook tdd_guard): najpierw czerwony test, potem kod. Ten krok to TYLKO szkielet —
  testy kontraktowe portów mają być czerwone (bez implementacji), nie pełna funkcjonalność.
- 2026-10-13 — Plan kroku zapisany PRZED kodem w 06-delivery/001-*.md (core-delivery-lifecycle); numer wersji
  wg core-semver, ale tag/push/publikacja tylko za zgodą użytkownika — nie teraz. Nic nie commitować.

## Pułapki i ślepe uliczki

## Otwarte pytania
