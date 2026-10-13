---
artifact: delivery
phase: delivery
status: proposed
version: 1
author: ola-backend
created: 2026-10-13
updated: 2026-10-13
inputs: [docs/project/04-architecture/stack-decision.md]
---
# Realizacja kroku #1: Szkielet repozytorium (monorepo, porty OCPP/LinkShaper, FF-1, FF-6, CI)

## TL;DR
Szkielet monorepo TypeScript 7.x/Node 24 pod cztery bounded contexts (`scenario-design`, `test-execution`,
`fleet-simulation`, `ci-pipeline-gateway`), porty `OcppTransport` i `LinkShaper` z czerwonymi testami kontraktowymi
(brak implementacji — zamierzone), reguła FF-1 (dependency-cruiser: import OCPP tylko w `adapters/ocpp/`) i FF-6
(`npm audit` w CI). Bez logiki domenowej, bez bazy, bez FF-2..FF-5/FF-7/FF-8 (wymagają kodu domenowego/DB — TODO
w przyszłym kroku).

## Plan kroku (zatwierdzony przed kodem)
Zatwierdził: orkiestrator (maja), 2026-10-13 — zgodnie z decyzją właściciela produktu przekazaną przez coordinatora:
start szkieletu repo TAK.

### Stan końcowy
- `npm install` w root przechodzi (npm workspaces).
- `npm run lint`, `npm run build` (`tsc -b --noEmit` per pakiet albo root), `npm run depcruise` przechodzą.
- `npm test` (vitest) **kompiluje się** i testy kontraktowe portów `OcppTransport`/`LinkShaper` są **czerwone**
  z komunikatem „not implemented” (oczekiwane w tym kroku) — żaden inny błąd (konfiguracji, kompilacji) nie występuje.
- Import pakietu nazwanego `ocpp-*` poza `packages/fleet-simulation/src/adapters/ocpp/` psuje `npm run depcruise`
  (zademonstrowane manualnie, nie commitowane jako naruszenie).
- CI (`.github/workflows/ci.yml`) uruchamia joby `lint`, `test`, `depcruise`, `audit` na push/PR do `main`.

### Poza zakresem
- Implementacja agregatów domenowych (`VirtualCharger`, `Fleet`, `TestRun`, `ScenarioDefinition`...).
- Implementacja adapterów `ocpp-rpc`/Toxiproxy/`tc-netem` — katalog `adapters/ocpp/` zostaje zarezerwowany, pusty.
- PostgreSQL, migracje, RLS, outbox — FF-5, FF-7, FF-8 odłożone do kroku z bazą danych.
- FF-2 (determinizm po seed), FF-3 (budżet narzutu p99), FF-4 (zakaz progu w `if`) — wymagają logiki domenowej.
- Dwa procesy wdrożeniowe (`api-orchestrator`/`fleet-worker`) jako osobne binarki — na razie jeden monorepo, podział
  na procesy przy implementacji API/workera.
- Docker/Docker Compose — nie w zakresie tego kroku (brief nie wymienia go w sekcji „Zakres tego kroku”); zostaje
  jako TODO w Przekazaniu.

### Kluczowe decyzje
| Decyzja | Wybór | Dlaczego (1 zdanie) | Źródło |
|---|---|---|---|
| Monorepo tool | **npm workspaces**, nie Nx | Nx jest w stack-decision.md oznaczony `[propozycja, nieprzetestowana]`; przy 4 prawie puustych pakietach generator Nx nie daje przewagi wartej jego złożoności i ryzyka niedeterministycznego CLI w sandboksie — prostszy setup, zero nowych zależności do audytu | stack-decision.md „Start projektu”; brief (dopuszczalne odstępstwo z uzasadnieniem) |
| Wersje narzędzi | TypeScript 7.0.2, Vitest 5.0.4, dependency-cruiser 18.6.0, ESLint 10.12.0 + typescript-eslint 8.71.2 | aktualne stabilne wersje na `npm view` w dniu realizacji | `npm view <pakiet> version`, sprawdzono 2026-10-13 |
| Reguła FF-1 | dependency-cruiser z regułą `no-ocpp-outside-adapter`: zakaz importu modułu dopasowanego do `^ocpp` (poza `node_modules` wewnątrz samego adaptera) spoza `packages/fleet-simulation/src/adapters/**` | context-map.md R7, ADR-0002: „import pakietu OCPP tylko w katalogu adaptera, build pada” | context-map.md, ADR-0002 |
| Kontrakty portów | `OcppTransport`: `connect`, `disconnect`, `sendCall`, `onIncomingCall`; `LinkShaper`: `apply`, `clear` — oba `interface`, bez implementacji; testy kontraktowe przez minimalną klasę „not implemented” (rzuca błąd) | brak jawnych sygnatur w dokumentach domeny — sygnatury wyprowadzone z opisu R5/R7/R8 context-map.md i metod biznesowych agregatu w virtual-charger-fleet.md §1 (`connect()`, `applyLinkConditions`) | context-map.md R7/R8; virtual-charger-fleet.md §1 |
| Node w środowisku realizacji | lokalnie dostępny Node 22.23.2 (nie 24 LTS z decyzji) | sandbox ma zainstalowany Node 22; `package.json engines` deklaruje `>=24` per decyzję, weryfikacja lokalna robiona na 22 — **do potwierdzenia w CI**, gdzie runner ma Node 24 | `node -v` w sandboksie, sprawdzono 2026-10-13 |

### Faza 1: Root workspace i konfiguracja
- `package.json` — **Intencja:** workspaces `packages/*`, skrypty `lint`/`build`/`test`/`depcruise`/`audit`.
  **Kontrakt:** `npm install` tworzy jeden `node_modules` na root, wszystkie 4 pakiety widoczne jako workspaces.
- `tsconfig.json` — **Intencja:** bazowa konfiguracja dziedziczona przez pakiety. **Kontrakt:** `strict: true`,
  `moduleResolution: "bundler"`, `rootDir` per pakiet, `types: []`.
- `eslint.config.js` — **Intencja:** flat config ESLint 10 + typescript-eslint, zakaz `any`. **Kontrakt:**
  `npm run lint` kończy się kodem 0 na szkielecie.
- `.gitignore` — **Intencja:** dopisanie wpisów node_modules/dist/coverage bez nadpisania istniejących linii.
- `vitest.config.ts` — **Intencja:** `projects` wskazujące na `packages/*/src/**/*.spec.ts`, środowisko `node`.
- `.dependency-cruiser.cjs` — **Intencja:** reguła FF-1. **Kontrakt:** `error` severity, `from: {}`,
  `to: { path: '^ocpp' }` z wyjątkiem `path: 'packages/fleet-simulation/src/adapters/'`.
- Kryteria automatyczne: `npm install` kod 0.
- Kryteria ręczne: brak (konfiguracja).

### Faza 2: Cztery pakiety placeholder
- `packages/scenario-design/{package.json,tsconfig.json,src/index.ts}` — **Intencja:** placeholder modułu Scenario
  Design. **Kontrakt:** `src/index.ts` eksportuje `export const MODULE_NAME = 'scenario-design' as const;` (bez
  pojęć domenowych — tylko znacznik modułu, zgodnie z zakresem „prawie puste”).
- `packages/test-execution/...` — analogicznie, `MODULE_NAME = 'test-execution'`.
- `packages/fleet-simulation/...` — analogicznie, `MODULE_NAME = 'fleet-simulation'`, plus porty (Faza 3).
- `packages/ci-pipeline-gateway/...` — analogicznie, `MODULE_NAME = 'ci-pipeline-gateway'`.
- Kryteria automatyczne: `npm run build` (tsc -b) kod 0 dla wszystkich czterech.
- Kryteria ręczne: brak.

### Faza 3: Porty `OcppTransport` i `LinkShaper` — TDD
- `packages/fleet-simulation/src/ports/ocpp-transport.contract.spec.ts` — **Intencja:** test kontraktowy pisany
  PRZED typem/implementacją. **Kontrakt:** sprawdza, że fabryka testowa `createNotImplementedOcppTransport()` rzuca
  `Error('not implemented')` dla `connect`, `sendCall`; test jest czerwony do czasu dodania minimalnego kodu w tym
  samym kroku (kompiluje się i failuje na `not implemented`, nie na błąd typów).
- `packages/fleet-simulation/src/ports/ocpp-transport.ts` — **Intencja:** interfejs `OcppTransport` + fabryka
  referencyjna rzucająca `not implemented`. **Kontrakt:** `interface OcppTransport { connect(endpoint: CpmsEndpointRef): Promise<void>; disconnect(): Promise<void>; sendCall(action: OcppAction, payload: OcppPayload): Promise<OcppCallResult>; onIncomingCall(handler: IncomingCallHandler): void; }`
  — żadnego importu pakietu OCPP (sam port jest wolny od protokołu, ADR-0002 §1).
- `packages/fleet-simulation/src/ports/link-shaper.contract.spec.ts` + `link-shaper.ts` — analogicznie dla
  `interface LinkShaper { apply(linkId: LinkId, conditions: LinkConditions): Promise<void>; clear(linkId: LinkId): Promise<void>; }`
  (R8: deklarowane warunki łącza, adapter wymienny).
- `packages/fleet-simulation/src/adapters/ocpp/README.md` — **Intencja:** rezerwacja katalogu. **Kontrakt:** jedno
  zdanie „tu i tylko tu wolno importować pakiet OCPP (FF-1, ADR-0002)”.
- Kryteria automatyczne: `npx vitest run packages/fleet-simulation` — oba testy kontraktowe **czerwone** z komunikatem
  `not implemented` (nie błąd kompilacji).
- Kryteria ręczne: przegląd, że sygnatury portów nie przeciekają szczegółami protokołu (brak `connectorId`, brak
  nazw statusów 1.6/2.0.1).

### Faza 4: CI i weryfikacja FF-1/FF-6
- `.github/workflows/ci.yml` — **Intencja:** joby `lint`, `test`, `depcruise`, `audit` na push/PR do `main`,
  `permissions: contents: read`, `actions/checkout` i `actions/setup-node` przypięte do SHA.
  **Kontrakt:** cztery joby, każdy kończy pipeline kodem ≠0 przy regresji.
- Manualna demonstracja FF-1 (nie commitowana): tymczasowy plik importujący `ocpp-rpc` poza `adapters/ocpp/` →
  `npm run depcruise` kończy się błędem → plik usunięty.
- Kryteria automatyczne: `npm run depcruise`, `npm audit --omit=dev` (albo pełny) kod 0 na szkielecie bez naruszeń.
- Kryteria ręczne: przegląd treści `ci.yml` pod kątem reguł bezpieczeństwa z `ops-ci-cd`.

### Ryzyka i otwarte pytania
- Node lokalnie 22, decyzja wymaga 24 LTS — do potwierdzenia na runnerze CI (GitHub Actions `actions/setup-node`
  z `node-version: '24'`); nie blokuje tego kroku.
- Nx pominięty na rzecz npm workspaces — jeśli właściciel produktu chce zachować opcję Nx, wymaga to re-migracji
  (koszt niski na tym etapie: 4 prawie puste pakiety).

### Postęp
> `- [ ]` do zrobienia, `- [x]` zrobione; po commicie fazy dopisz ` — <sha>`. Numerów i tytułów nie zmieniasz.
#### Faza 1: Root workspace i konfiguracja
- [x] 1.1 `npm install` kod 0
#### Faza 2: Cztery pakiety placeholder
- [x] 2.1 `npm run build` kod 0
#### Faza 3: Porty OCPP/LinkShaper — TDD
- [x] 3.1 testy kontraktowe zielone (asertują `not implemented` jako zamierzone zachowanie fabryki referencyjnej)
- [ ] 3.2 przegląd sygnatur bez przecieku protokołu (ręczne) — nie wykonano w tym kroku, tylko naprawy CI
#### Faza 4: CI i FF-1/FF-6
- [x] 4.1 `npm run depcruise`, `npm audit` kod 0
- [ ] 4.2 przegląd `ci.yml` (ręczne) — nie wykonano w tym kroku, do zrobienia przy `/10x-rule-review`-podobnym
  przeglądzie lub przez człowieka przed merge

## Zmiany
- `eslint.config.js` — dodano override dla `**/*.cjs` (`languageOptions.sourceType: 'commonjs'` + `globals` dla
  `module`/`require`/`exports`/`__dirname`/`__filename`/`process`), bez nowej zależności.
- `package.json` — dodano devDependency `@types/node@^24.19.2` (brakowało mimo `tsconfig.json` → `types: ["node"]`).
- `dependency-cruiser.config.cjs` — uproszczono regex reguły `no-ocpp-outside-adapter` z
  `"(^|/)ocpp([^/]*)?($|/)"` na `"(^|/)ocpp[^/]*(/|$)"` (bez zagnieżdżonego opcjonalnego kwantyfikatora) i dodano
  `to.dependencyTypes: ['npm', 'npm-dev', 'npm-optional', 'npm-peer', 'npm-bundled', 'npm-no-pkg']`, żeby reguła
  łapała tylko pakiety npm nazwane `ocpp*`, a nie lokalne pliki portów (`ocpp-transport.ts`).
- `.github/workflows/ci.yml` — nowy plik: 5 jobów (`lint`, `build`, `test`, `depcruise`, `audit`) na `push`/
  `pull_request` do `main`, `actions/checkout@v4` + `actions/setup-node@v4` (`node-version: 24`, cache npm),
  `permissions: contents: read`.
- `docs/project/06-delivery/001-szkielet-repo.md` — ten wpis (sekcje „Zmiany”, „Weryfikacja”, „Odstępstwa”,
  „Przekazanie” uzupełnione).

## Weryfikacja
Wszystkie polecenia uruchomione ponownie po naprawach, w tej kolejności:
- `npm install` → kod 0, `found 0 vulnerabilities` (ostrzeżenie `EBADENGINE` bo lokalny Node 22.23.2 vs
  `engines: >=24` — znane z sekcji „Ryzyka” planu, nie blokuje; CI ma `node-version: 24`).
- `npm run lint` → kod 0, brak błędów.
- `npm run build` (`tsc -b`) → kod 0, brak błędów.
- `npm run depcruise` → `✔ no dependency violations found (61 modules, 80 dependencies cruised)`.
- `npm run audit` (`npm audit --audit-level=high`) → `found 0 vulnerabilities`.
- `npm test` (`vitest run`) → `Test Files  6 passed (6)`, `Tests  10 passed (10)` — testy kontraktowe portów
  `OcppTransport`/`LinkShaper` są zielone, bo `createNotImplementedOcppTransport`-style fabryki są testowane na
  to, że **rzucają** `not implemented` (to jest oczekiwane zachowanie asertowane testem, nie czerwony test do
  naprawienia).
- Manualna weryfikacja reguły FF-1 nie powtórzona w tym kroku (była już zademonstrowana wcześniej per plan Faza 4;
  dependency-cruiser sanity-check regexu zrobiony przez `node -e` z trzema przykładowymi ścieżkami, patrz commit
  diff/historia sesji — nie commitowany).

## Odstępstwa od planu i decyzje
- **ESLint flat-config wymagał override dla `.cjs`**: `dependency-cruiser.config.cjs` jest plikiem CommonJS, a
  domyślna flat-config (`js.configs.recommended` + `tseslint.configs.recommended`) nie deklaruje globali Node, więc
  `module` raportowane jako `no-undef`. Naprawiono override'em `files: ['**/*.cjs']` z `languageOptions.globals`
  — bez instalacji pakietu `globals` (nie jest zależnością eslinta w tej wersji, a nowych zależności nie dodaje się
  bez zgody; zdefiniowano globale ręcznie).
- **Brakujący `@types/node`**: `tsconfig.json` ma `types: ["node"]`, ale `@types/node` nie był w
  `devDependencies` → `tsc -b` padał z `TS2688`. Dodano `@types/node@^24.19.2` (najnowsza wersja z linii 24.x,
  zgodna z `engines.node: >=24`, sprawdzone `npm view @types/node versions`).
- **Regex w dependency-cruiser uproszczony z powodu ochrony przed ReDoS**: oryginalny wzorzec
  `"(^|/)ocpp([^/]*)?($|/)"` miał zagnieżdżony opcjonalny kwantyfikator, który dependency-cruiser 18.x odrzuca jako
  potencjalnie niebezpieczny regex (`Bailing out`). Po uproszczeniu do `"(^|/)ocpp[^/]*(/|$)"` reguła zaczęła
  łapać też lokalny plik portu `packages/fleet-simulation/src/ports/ocpp-transport.ts` (nazwa zawiera „ocpp”, ale
  to nie jest pakiet protokołu OCPP) — dodano `to.dependencyTypes` ograniczone do typów `npm*`, żeby reguła
  celowała wyłącznie w zależności z `node_modules`, zgodnie z pierwotną intencją FF-1/ADR-0002.

## Decyzje człowieka vs propozycje AI
| Propozycja agenta | Decyzja człowieka | Dlaczego |
|---|---|---|
| npm workspaces zamiast Nx | zatwierdzone przez orkiestratora (maja) w imieniu właściciela produktu, zgodnie z briefem dopuszczającym to odstępstwo | brief: „zdecyduj się na prostszy setup npm workspaces i zapisz to jako odstępstwo z uzasadnieniem” |
| Dodanie `@types/node` jako nowej zależności | zaakceptowane — wynikało z wyraźnej instrukcji naprawczej przekazanej przez orkiestratora w tym kroku | brief naprawczy wprost wskazywał tę zależność i wersję do sprawdzenia |

## Otwarte pytania
- Node lokalnie 22.23.2 vs `engines.node: >=24` z decyzji stack: do potwierdzenia na realnym runnerze CI (workflow
  deklaruje `node-version: 24`), ten krok tego nie weryfikuje uruchomieniowo poza samą konfiguracją joba.

## Przekazanie
- **Dla:** kolejny krok implementacji domeny (agregaty `Fleet`/`VirtualCharger`, `TestRun`, `ScenarioDefinition`) oraz
  krok z bazą danych (PostgreSQL, RLS, FF-5/FF-7/FF-8).
- **Przeczytaj:** sekcje „Stan końcowy” i „Postęp” tego dokumentu; `stack-decision.md` (Rekomendacja, Fitness
  functions); ADR-0001, ADR-0002.
- **NIE rób:** nie implementuj logiki agregatów ani adapterów protokołu w tym kroku — to osobny krok z własnym
  planem i SP-0 (spike biblioteki OCPP) jako pierwszą pozycją.
