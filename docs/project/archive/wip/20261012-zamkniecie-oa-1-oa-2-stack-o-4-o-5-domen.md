---
task: zamkniecie-oa-1-oa-2-stack-o-4-o-5-domen
status: done
by: maja
started: 2026-10-12 20:35
updated: 2026-10-12 20:46
branch: main
---
# Zamknięcie OA-1/OA-2 (stack) + O-4/O-5 (domena)

## Cel i kryterium „gotowe”
Zamknąć OA-1/OA-2 w stack-decision.md+ADR-0001 (status accepted) i O-4/O-5 w modelu domenowym (strategic.md,
decisions.md, concepts/virtual-charger-fleet.md), bez przechodzenia do szkieletu repo. Gotowe = check zielony,
lint czysty, dziennik zapisany.

## Kroki
- [ ] 1. tomasz-solution-architect: OA-1 (TS/Node potwierdzony), OA-2 (SaaS multi-tenant, hostujemy sami) →
      stack-decision.md + ADR-0001 status accepted, konsekwencje multi-tenant (tenant_id/izolacja w PostgreSQL)
      dopisane explicite. ← następny
- [ ] 2. ewa-ddd-analyst: O-4 (ChargePointId unikalny per Fleet) i O-5 (jedna wersja OCPP per Fleet) →
      strategic.md, decisions.md (D-00X), concepts/virtual-charger-fleet.md (niezmiennik agregatu Fleet).
- [ ] 3. Przegląd, journal log, project_record.py check, polish_lint na zmienionych plikach.
- [ ] 4. Status do coordinatora: co zamknięte + lista pytań realnie blokujących START szkieletu repo (nie całe MVP).

## Następna czynność
Zlecić równolegle kroki 1 i 2 (niezależne pliki), potem przegląd.

## Ustalenia z rozmowy
- 2026-10-12 — Coordinator przekazał rozstrzygnięcia właściciela produktu: OA-1 TS/Node (zespół zna), OA-2 SaaS
  multi-tenant hostowany przez nas (bez on-prem w MVP), O-4 ChargePointId unikalny per flota, O-5 jedna wersja
  OCPP per flota. Wszystkie zgodne z wcześniejszą rekomendacją.
- 2026-10-12 — Status plików stack-decision.md/ADR-0001 ma iść na `accepted` (decyzja właściciela produktu
  przekazana przez coordinatora) — nie czekamy z tym na bezpośrednie potwierdzenie w tej sesji, bo to relacja
  coordinator→subagent z zadaniem wprost.
- 2026-10-12 — Nie przechodzić do szkieletu repo/kodu w tym kroku — to osobna decyzja, coordinator czeka równolegle.

## Pułapki i ślepe uliczki

## Otwarte pytania
