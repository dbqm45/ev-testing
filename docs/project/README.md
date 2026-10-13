<!-- WYGENEROWANO przez .claude/hooks/project_record.py — nie edytuj ręcznie -->
# Dziennik projektu

**Bieżąca faza:** Realizacja  ·  **Do akceptacji:** 3  ·  [Dziennik zdarzeń](journal.md)  ·  [Rejestr decyzji](decisions.md)

| Faza | Artefakt | Status | Wersja | Autor | Aktualizacja | TL;DR |
|---|---|---|---|---|---|---|
| Domena | [Domena: podsumowanie (plik docs/project/02-domain/strategic.md)](02-domain/strategic.md) | proposed | 4 | ewa-ddd-analyst | 2026-10-13 | Produkt sprzedaje **werdykt o wydaniu** CPMS, nie symulator OCPP — rdzeń: wierna symulacja ładowarek, deklaratywny scenariusz z awariami, we… |
| Architektura i stack | [0001. Jeden język dla całej platformy MVP: TypeScript na Node.js LTS, z Symulacją floty jako osobnym procesem](04-architecture/adr/0001-jeden-jezyk-typescript-node-dla-mvp.md) | accepted | 1 | tomasz-solution-architect | 2026-10-12 |  |
| Architektura i stack | [0002. Izolacja OCPP: port `OcppTransport` z typami generowanymi ze schematów, reguła importu wymuszana w CI](04-architecture/adr/0002-izolacja-ocpp-za-portem-wymuszana-w-ci.md) | proposed | 1 | tomasz-solution-architect | 2026-10-12 |  |
| Architektura i stack | [Decyzja o stacku: platforma testowania infrastruktury ładowania EV (MVP)](04-architecture/stack-decision.md) | accepted | 2 | tomasz-solution-architect | 2026-10-12 | Stack (potwierdzony, OA-1):** TypeScript 7.x na Node.js 24 LTS — jeden język na cztery konteksty; modularny monolit, dwa procesy: `api-orche… |
| Realizacja | [Realizacja kroku #1: Szkielet repozytorium (monorepo, porty OCPP/LinkShaper, FF-1, FF-6, CI)](06-delivery/001-szkielet-repo.md) | proposed | 1 | ola-backend | 2026-10-13 | Szkielet monorepo TypeScript 7.x/Node 24 pod cztery bounded contexts (`scenario-design`, `test-execution`, |

## Ostatnie przekazanie — z [06-delivery/001-szkielet-repo.md](06-delivery/001-szkielet-repo.md)

- **Dla:** kolejny krok implementacji domeny (agregaty `Fleet`/`VirtualCharger`, `TestRun`, `ScenarioDefinition`) oraz
  krok z bazą danych (PostgreSQL, RLS, FF-5/FF-7/FF-8).
- **Przeczytaj:** sekcje „Stan końcowy” i „Postęp” tego dokumentu; `stack-decision.md` (Rekomendacja, Fitness
  functions); ADR-0001, ADR-0002.
- **NIE rób:** nie implementuj logiki agregatów ani adapterów protokołu w tym kroku — to osobny krok z własnym
  planem i SP-0 (spike biblioteki OCPP) jako pierwszą pozycją.

## Ostatnie zdarzenia

| Kiedy | Kto | Faza | Zdarzenie |
|---|---|---|---|
| 2026-10-12 20:48 | maja | architecture | Naprawiono niespójność ADR-0001 (SP-0): kryterium porzucenia nie przełącza już na Python (opcja C) po rozstrzygnięciu OA-1 — pisane własne ramkowanie OCPP w TS/Node, zgodnie ze stack-decision.md R-2. D-012 dopisane. |
| 2026-10-13 17:10 | maja | meta | Start pracy w toku: Zamknięcie O-7 + szkielet repo TS/Node (TDD) (docs/project/wip/zamkniecie-o-7-szkielet-repo-ts-node-tdd.md) |
| 2026-10-13 17:15 | maja | domain | Zamknięto O-7 (timeout TestRun -> ERRORED, w duchu O-1, bez czwartego stanu). D-013 dopisane. Naprawiona przy tym spójność ci-integration.md (mapowanie ABORTED/ERRORED na GateDecision). Pozostaje otwarte: lokalne pytanie w scenario-test-run.md B9 o ręczne przerwanie TestRun (werdykt ABORTED bez wyzwalacza, jeśli funkcja nie wejdzie do MVP) oraz brak ADR dla granic bounded contexts (zadanie architekta, nie pytanie do właściciela produktu). |
| 2026-10-13 17:37 | maja | delivery | Szkielet repo postawiony (ola-backend): monorepo npm workspaces TS/Node 24, 4 pakiety per bounded context (scenario-design, test-execution, fleet-simulation, ci-pipeline-gateway), porty OcppTransport/LinkShaper z fabryka not-implemented + testy kontraktowe (zielone, asertuja oczekiwane 'not implemented'), dependency-cruiser FF-1 (izolacja OCPP), .github/workflows/ci.yml (lint+build+test+depcruise+audit), @types/node dodany jako devDependency. Wszystkie 6 komend weryfikacyjnych zielone. Raport: docs/project/06-delivery/001-szkielet-repo.md (status proposed). Nic nie zacommitowane. |
| 2026-10-13 17:37 | nieznany | meta | Praca w toku zamkniecie-o-7-szkielet-repo-ts-node-tdd: done |
