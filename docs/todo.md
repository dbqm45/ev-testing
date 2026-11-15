# TODO

Odhaczone pozycje są zrobione (`- [x]`). Kierunek produktu: [`roadmap.md`](roadmap.md).

## Metody formalne — zapisane 2026-11-15
Uzasadnienie, miejsca w kodzie, hipoteza i kolejność: [`plans/2026-11-15-metody-formalne.md`](plans/2026-11-15-metody-formalne.md).
Decyzja 2026-11-15: na razie bez zmian w kodzie, wrócić później.
- [ ] **Pilot: model TLA+ kolejki offline** (`txCall` w `internal/charger/charger.go`) — kolejność Start/Stop/MeterValues,
  Stop nigdy nie ginie, duplikat po zerwaniu; hipoteza: po `ErrTimeout` wiadomość nie trafia do kolejki
  [niezweryfikowane].
- [ ] **Ślad TLC → scenariusz `evtest` i test w Go** — dla każdego kontrprzykładu z pilotu; czerwony przed poprawką.
- [ ] **Model obok kodu** (np. `internal/charger/formal/`) z commitem, który opisuje; decyzja o TLC w CI.
- [ ] **Reconnect po cichej utracie sieci z HTTP 409** — TLA+ z żywotnością (ładowarka w końcu wraca online).
- [ ] **Firmware w trakcie sesji (FW-004)** — instalacja nigdy nie przerywa transakcji, także przy Reset i restarcie.
- [ ] **Composite schedule** — Z3: harmonogram z `stackLevel` nigdy nie przekracza limitu A/W.
