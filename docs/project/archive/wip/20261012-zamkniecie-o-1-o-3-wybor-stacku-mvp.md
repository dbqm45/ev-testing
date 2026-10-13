---
task: zamkniecie-o-1-o-3-wybor-stacku-mvp
status: done
by: maja
started: 2026-10-12 20:13
updated: 2026-10-12 20:31
branch: main
---
# Zamknięcie O-1..O-3 + wybór stacku MVP

## Cel i kryterium „gotowe”
Zamknąć O-1/O-2/O-3 w modelu domenowym wg decyzji właściciela produktu (D-004..D-007 w decisions.md) i zlecić
wybór stacku MVP. Gotowe = pliki zaktualizowane, `project_record.py check` zielony, `stack-decision.md` + ADR
istnieją w docs/project/04-architecture/.

## Kroki
- [ ] 1. ewa-ddd-analyst: zamknąć O-1/O-2/O-3 w strategic.md + concepts/*.md + glossary.md, dopisać D-004..D-007
      do decisions.md. (zlecone, w toku) ← następny
- [ ] 2. tomasz-solution-architect: stack-decision.md + ADR w 04-architecture/. (zlecone równolegle, w toku)
- [ ] 3. Przegląd obu wyników, journal.md log, polish_lint, project_record.py check.
- [ ] 4. Podsumowanie dla użytkownika (coordinator).

## Następna czynność
Czekać na notyfikacje obu agentów (a60a49d4eabfadeed=ewa-ddd-analyst, ad33df6308713c9a8=tomasz-solution-architect),
potem przegląd + zapis dziennika.

## Ustalenia z rozmowy
- 2026-10-12 — Właściciel produktu rozstrzygnął O-1 (ERRORED≠FAILED), O-2a (mianownik=wszystkie komunikaty OCPP
  w TestRun), O-2b (p95 per cały TestRun), O-3 (Fleet efemeryczna, bez puli trwałej) — wszystkie zgodnie z
  rekomendacją z strategic.md.
- 2026-10-12 — Coordinator zlecił też krok 2 (stack-decision) równolegle z zamknięciem pytań, bo trzy twarde
  ograniczenia architektoniczne są już znane i niezależne od szczegółów O-1..O-3.

## Pułapki i ślepe uliczki

## Otwarte pytania
