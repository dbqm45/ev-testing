# Metody formalne w evtest — notatka do powrotu (2026-11-15)

Stan: propozycja, bez zmian w kodzie (decyzja 2026-11-15: wrócić później). Kod i scenariusze czytane w commicie
`e0b1a9a` (`chore(release): 0.1.2`) — przed powrotem sprawdź, czy `internal/charger/charger.go` i biblioteka
scenariuszy się zmieniły. Lista zadań: [`../todo.md`](../todo.md).

## Czy metody formalne przydadzą się w `ev-testing`?
Tak, i to bardziej niż w typowej aplikacji. `evtest` testuje dokładnie to, w czym metody formalne są najmocniejsze:
maszyny stanów, zgubione wiadomości, ponowienia i reconnect.

**Najmocniejsze dopasowanie: kontrprzykład z TLC jako scenariusz `evtest`.**
- `evtest` ma własne osie czasu w YAML (`at:` i `action:` w `internal/scenario/library/`) oraz wstrzykiwanie awarii:
  disconnect, gubienie odpowiedzi w mock CPMS, odrzucanie duplikatów połączeń.
- Ślad z TLC ma tę samą postać: krok po kroku, co się stało i w jakiej kolejności.
- Można więc przetłumaczyć kontrprzykład na scenariusz `evtest` i uruchomić go na prawdziwym CPMS. TLC znajduje
  rzadki przeplot, `evtest` sprawdza, czy prawdziwy backend się na nim wywraca. Tego nie robi ani sam model, ani sam
  losowy chaos.

**Konkretne miejsca w kodzie, które warto zamodelować:**

| Miejsce | Narzędzie | Właściwość do sprawdzenia |
|---|---|---|
| Kolejka offline transakcji (`txCall` w `internal/charger/charger.go`) | TLA+ | Start, Stop i MeterValues dostarczone w kolejności; Stop nigdy nie ginie; co dzieje się z wiadomością wysłaną tuż przed zerwaniem połączenia (ponowna wysyłka i duplikat po stronie CPMS) |
| Reconnect po cichej utracie sieci i HTTP 409 przy ponownym połączeniu (FAIL z demo w README) | TLA+ z żywotnością | „ładowarka w końcu wraca online”, gdy CPMS trzyma stare, półotwarte połączenie |
| Firmware w trakcie sesji (scenariusz FW-004, `fw_update_during_charging.yaml`) | TLA+ | instalacja nigdy nie przerywa aktywnej transakcji, także przy Reset albo restarcie w trakcie |
| Profile ładowania i composite schedule (`dom-ev-smart-charging`) | Z3 | złożony harmonogram z `stackLevel` nigdy nie przekracza limitu A/W dla żadnej kombinacji profili |

**Hipoteza do sprawdzenia, nie znalezisko:** w `txCall` wiadomość jest kolejkowana ponownie po `ErrConnLost`, ale nie
po `ErrTimeout`. Model w TLA+ szybko pokazałby, czy po timeoucie można zgubić StopTransaction, czy obsługuje to kod
wywołujący. Całej ścieżki wywołań nie czytano [niezweryfikowane].

**Powiązanie z fabryką `tf`:** procedura (drabina kosztu, kontrprzykład → test, granice modelu) i uruchomione
przykłady Z3, TLA+ i Alloy są w skillu `qa-formal-methods` (repo `dbqm45/tf`, nakładka `pack-it`). Wiedza EV dla
agentów jest dziś w `pack-ev` w `tf`; czy zostanie tam, czy przejdzie do `ev-intelligence`, jest otwarte
(pozycja K10 w `tf/docs/todo.md`, wstrzymana do tej decyzji).

## Proponowana kolejność
1. **Pilot:** model TLA+ kolejki offline z `txCall` — stany połączenia, wysyłka, odpowiedź, timeout, zerwanie, flush
   po BootNotification. Właściwości: kolejność Start/Stop/MeterValues, Stop nigdy nie ginie, duplikat po zerwaniu
   jawnie dozwolony (CPMS musi go odróżnić). Sprawdzenie hipotezy o `ErrTimeout`.
2. **Kontrprzykład → scenariusz i test:** każdy ślad TLC tłumaczony na oś czasu YAML w `internal/scenario/library/`
   (zgubiona odpowiedź → błąd mock CPMS, utrata sieci → `disconnect`) i na test w Go, czerwony przed poprawką.
3. **Model w repo obok kodu** (np. `internal/charger/formal/`) z commitem kodu, który opisuje; zmiana protokołu
   w kodzie bez zmiany modelu to ustalenie w przeglądzie. Uruchamianie TLC w CI — osobna decyzja (Java, czas).
4. **Kolejne modele po wyniku pilotu:** reconnect z HTTP 409, firmware w trakcie sesji, composite schedule (Z3).

Narzędzia sprawdzone 2026-11-15 w innym repo (`tf`, skill `qa-formal-methods`): `tla2tools.jar` z wydania v1.8.0
(TLC rev bc1b506) na OpenJDK 21, Alloy 6.2.0, `z3-solver` 4.15.4.
