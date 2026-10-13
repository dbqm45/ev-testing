---
artifact: journal
phase: meta
status: accepted
version: 1
author: system
created: 2026-10-12
updated: 2026-10-13
inputs: []
---
# Dziennik projektu
<!-- Tylko dopisywanie. Najłatwiej: python3 .claude/hooks/project_record.py log --by <kto> --phase <faza> "<co i dlaczego>" -->

| Kiedy | Kto | Faza | Zdarzenie |
|---|---|---|---|
| 2026-10-12 19:47 | system | meta | Utworzono dziennik projektu (docs/project/) |
| 2026-10-12 19:47 | maja | meta | Start pracy w toku: Model domenowy MVP EV testing platform (DDD) (docs/project/wip/model-domenowy-mvp-ev-testing-platform-d.md) |
| 2026-10-12 20:08 | maja | domain | Model domenowy MVP (ewa-ddd-analyst): 4 bounded contexts (Projektowanie scenariuszy, Wykonanie testu, Symulacja floty - core; Brama potoku CI - supporting), agregaty i VO wg dom-ev-charging/ddd-tactical-design/ddd-archetypes/ddd-context-mapping. Artefakty: docs/project/02-domain/{strategic.md,glossary.md,context-map.md,concepts/*.md}. 13+5 otwartych pytań do właściciela produktu/architekta. |
| 2026-10-12 20:08 | nieznany | meta | Praca w toku model-domenowy-mvp-ev-testing-platform-d: done |
| 2026-10-12 20:13 | maja | meta | Start pracy w toku: Zamknięcie O-1..O-3 + wybór stacku MVP (docs/project/wip/zamkniecie-o-1-o-3-wybor-stacku-mvp.md) |
| 2026-10-12 20:18 | maja | domain | Zamknięto O-1/O-2/O-3 w modelu domenowym wg decyzji właściciela produktu (D-004..D-007): ERRORED!=FAILED, mianownik max_error_rate=wszystkie komunikaty OCPP w TestRun, p95 per TestRun, Fleet efemeryczna (archetyp Accounting). Zaktualizowane: strategic.md, glossary.md, concepts/{scenario-test-run,virtual-charger-fleet,ci-integration}.md, decisions.md. |
| 2026-10-12 20:31 | maja | architecture | Wybór stacku MVP (tomasz-solution-architect): TypeScript/Node.js 24 LTS jako modularny monolit (api-orchestrator + fleet-worker), PostgreSQL (agregaty, rewizje append-only, outbox), dowód przebiegu w NDJSON+gzip (S3-compatible), bez brokera w MVP (outbox->worker, NATS jako przyszły krok), Toxiproxy+tc/netem dla LinkShaper. ADR-0001 (jeden język TS/Node), ADR-0002 (izolacja OCPP za portem, wymuszana w CI). Rekomendacja warunkowa (runner-up: Python+mobilityhouse/ocpp), 8 otwartych pytań (OA-1..OA-8) do właściciela produktu. Artefakty: docs/project/04-architecture/{stack-decision.md,adr/0001-*.md,adr/0002-*.md}. |
| 2026-10-12 20:31 | nieznany | meta | Praca w toku zamkniecie-o-1-o-3-wybor-stacku-mvp: done |
| 2026-10-12 20:35 | maja | meta | Start pracy w toku: Zamknięcie OA-1/OA-2 (stack) + O-4/O-5 (domena) (docs/project/wip/zamkniecie-oa-1-oa-2-stack-o-4-o-5-domen.md) |
| 2026-10-12 20:46 | maja | architecture | Zamknięto OA-1/OA-2 (stack-decision.md, ADR-0001 -> accepted) i O-4/O-5 (strategic.md, concepts/virtual-charger-fleet.md niezmienniki F1/F4) wg decyzji właściciela produktu. D-008 -> accepted, D-009..D-011 dopisane. Konsekwencja multi-tenant: tenant_id NOT NULL + RLS PostgreSQL, bez schema-per-tenant. Zgłoszona niespójność do rozwiązania: ADR-0001 kryterium porzucenia SP-0 (opcja C) vs stack-decision.md R-2 po OA-1 (nie zmieniamy języka) - nie naprawiona po cichu, do decyzji architekta w kolejnym kroku. |
| 2026-10-12 20:46 | nieznany | meta | Praca w toku zamkniecie-oa-1-oa-2-stack-o-4-o-5-domen: done |
| 2026-10-12 20:48 | maja | architecture | Naprawiono niespójność ADR-0001 (SP-0): kryterium porzucenia nie przełącza już na Python (opcja C) po rozstrzygnięciu OA-1 — pisane własne ramkowanie OCPP w TS/Node, zgodnie ze stack-decision.md R-2. D-012 dopisane. |
| 2026-10-13 17:10 | maja | meta | Start pracy w toku: Zamknięcie O-7 + szkielet repo TS/Node (TDD) (docs/project/wip/zamkniecie-o-7-szkielet-repo-ts-node-tdd.md) |
| 2026-10-13 17:15 | maja | domain | Zamknięto O-7 (timeout TestRun -> ERRORED, w duchu O-1, bez czwartego stanu). D-013 dopisane. Naprawiona przy tym spójność ci-integration.md (mapowanie ABORTED/ERRORED na GateDecision). Pozostaje otwarte: lokalne pytanie w scenario-test-run.md B9 o ręczne przerwanie TestRun (werdykt ABORTED bez wyzwalacza, jeśli funkcja nie wejdzie do MVP) oraz brak ADR dla granic bounded contexts (zadanie architekta, nie pytanie do właściciela produktu). |
| 2026-10-13 17:37 | maja | delivery | Szkielet repo postawiony (ola-backend): monorepo npm workspaces TS/Node 24, 4 pakiety per bounded context (scenario-design, test-execution, fleet-simulation, ci-pipeline-gateway), porty OcppTransport/LinkShaper z fabryka not-implemented + testy kontraktowe (zielone, asertuja oczekiwane 'not implemented'), dependency-cruiser FF-1 (izolacja OCPP), .github/workflows/ci.yml (lint+build+test+depcruise+audit), @types/node dodany jako devDependency. Wszystkie 6 komend weryfikacyjnych zielone. Raport: docs/project/06-delivery/001-szkielet-repo.md (status proposed). Nic nie zacommitowane. |
| 2026-10-13 17:37 | nieznany | meta | Praca w toku zamkniecie-o-7-szkielet-repo-ts-node-tdd: done |
