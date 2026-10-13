---
task: model-domenowy-mvp-ev-testing-platform-d
status: done
by: maja
started: 2026-10-12 19:47
updated: 2026-10-12 20:08
branch: main
---
# Model domenowy MVP EV testing platform (DDD)

## Cel i kryterium „gotowe”
Wypracować model domenowy MVP (z CONCEPT.md sekcja 16) metodą DDD: subdomeny/konteksty, agregaty, encje, VO,
zdarzenia, polityki, język wszechobecny, mapa kontekstów — zapisany w `docs/project/02-domain/` ze statusem `proposed`.
Gotowe = `python3 .claude/hooks/project_record.py check` przechodzi i artefakty mają TL;DR + Przekazanie.

## Kroki
- [x] 1. Przeczytać docs/CONCEPT.md (sekcje 1–2, 16, 17) — dowód: treść wczytana w tej sesji.
- [x] 2. Zlecić ewa-ddd-analyst analizę strategiczną + taktyczną MVP — dowód: 6 plików w docs/project/02-domain/
      (strategic.md, glossary.md, context-map.md, concepts/{virtual-charger-fleet,scenario-test-run,ci-integration}.md).
- [x] 3. Przegląd wyniku (skrócone TL;DR do ~10 linii), polish_lint czysty na wszystkich 6 plikach, dziennik
      + decisions.md (D-001..D-003), `project_record.py check` zielony — dowód: polecenia w tej sesji.
- [ ] 4. Krótkie podsumowanie dla użytkownika + propozycja następnego kroku (stack/szkielet repo) — bez implementacji. ← następny

## Następna czynność
Wysłać użytkownikowi podsumowanie z odnośnikami do docs/project/02-domain/ i propozycją następnego kroku
(solution-architect → stack-decision.md w 04-architecture/, po odpowiedzi na O-1..O-3). Po wysłaniu: `wip done`.

## Ustalenia z rozmowy
- 2026-10-12 — Użytkownik: zacząć od modelu domenowego dla MVP (sekcja 16 CONCEPT.md), nie całego konceptu.
- 2026-10-12 — Projekt nie przeszedł łańcucha /10x-shape → /10x-prd; brak prd.md/shape-notes.md. Decyzja: nie
  przerywać zadania, kontynuować z założeniami oznaczonymi [założenie], braki zgłosić jako otwarte pytania.
- 2026-10-12 — Nie commitować niczego w tej sesji (zapis na dysku bez git add/commit).

## Pułapki i ślepe uliczki

## Otwarte pytania
- Brak PRD/shape-notes → część decyzji domenowych (np. multi-tenant SaaS vs single-tenant, model rozliczeń/billing
  produktu samego SaaS) oparta na [założeniu] z CONCEPT.md, nie na potwierdzonym wymaganiu. → właściciel produktu.
