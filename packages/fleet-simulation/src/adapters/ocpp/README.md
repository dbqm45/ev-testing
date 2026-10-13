# Adapter OCPP (zarezerwowany katalog)

Tu i **tylko** tu wolno importować pakiet protokołu OCPP (np. `ocpp-rpc`) i tabelę tłumaczeń statusów 1.6/2.0.1.

Reguła wymuszona w CI: `npm run depcruise` (fitness function FF-1, `dependency-cruiser.config.cjs`,
reguła `no-ocpp-outside-adapter`). Patrz `docs/project/04-architecture/adr/0002-izolacja-ocpp-za-portem-wymuszana-w-ci.md`.

Implementacja adaptera jest poza zakresem kroku szkieletu (`docs/project/06-delivery/001-szkielet-repo.md`) —
wymaga SP-0 (spike biblioteki OCPP) jako pierwszej pozycji planu.
