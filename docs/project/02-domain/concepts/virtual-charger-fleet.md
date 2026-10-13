# Kontekst: Symulacja floty (Fleet Simulation) — core

Model wewnętrzny kontekstu, z `docs/CONCEPT.md` §1–§3 i §16 oraz skilla `dom-ev-charging`, dla solution-architect
i wykonawców tego kontekstu. Granice i relacje: [../context-map.md](../context-map.md). Pojęcia: [../glossary.md](../glossary.md).

**Zdanie-odpowiedzialność:** odwzorować zachowanie N ładowarek wobec CPMS na tyle wiernie, by test miał sens — i wiernie
zrelacjonować, co się stało. Ten kontekst **nie ocenia** CPMS; nie zna pojęcia progu ani werdyktu.

## 1. Agregat `VirtualCharger`

**Korzeń:** `ChargePointId` (identyfikator używany w ścieżce URL WebSocket). **Zasięg unikalności: jedna flota**
(`Fleet`) — **nie** globalnie w CPMS pod testem; rozstrzygnięte 2026-10-12 (właściciel produktu, O-4), niezmiennik
pilnuje tego agregat `Fleet` (F1 w sekcji 3).
**Granica:** jedna ładowarka. Uzasadnienie: stan zmienia się z częstotliwością Heartbeatu i MeterValues (sekundy),
a niezmienniki dotyczą pojedynczego urządzenia. Flota do 1000 instancji w jednym agregacie oznaczałaby konflikty zapisu
i ładowanie zbędnych danych.

### Encje i obiekty wartości

| Element | Rodzaj | Zawartość / uwagi |
|---|---|---|
| `ChargerModelProfileRef` | VO (odnośnik) | wskazanie typu (`ChargerModelProfile`) przez identyfikator — inny agregat, odwołanie po ID |
| `Evse` | encja (1..n) | jednostka ładująca jedno auto naraz; `EvseId`; **to ona ma stan operacyjny i na niej startuje transakcja** |
| `Connector` | encja (1..n w `Evse`) | typ wtyczki; aktywny jeden naraz. W OCPP 1.6 cała komunikacja używa płaskiego `connectorId` (0 = stacja) — **mapowanie `Evse`/`Connector` → `connectorId` należy do adaptera protokołu, nie do domeny** |
| `EvseOperationalState` | VO (maszyna stanów) | wewnętrzny, **wspólny dla obu wersji OCPP** stan: `Available`, `Preparing`, `Charging`, `SuspendedEV`, `SuspendedEVSE`, `Finishing`, `Unavailable`, `Faulted` |
| `OcppLinkState` | VO (maszyna stanów) | `Disconnected`, `Connecting`, `BootPending`, `Online`, `Offline`, `Reconnecting(attempt, nextDelay)` |
| `LinkConditions` | VO | `latency`, `jitter`, `packetLoss`, `bandwidthLimit`, `dnsFailure`, `tlsHandshakeFailure`, `tcpReset`, `disconnected` — **deklarowane** warunki łącza (§3) |
| `SimulatedChargingSession` | encja | `transactionId` (1.6: nadany przez CPMS; 2.0.1: wygenerowany przez stację), `idTag`, `meterStart`, `meterStop`, `startedAt`, `stoppedAt`, `stopReason`, `seqNo` (2.0.1) |
| `EnergyReading` | VO | wartość + jednostka (Wh/kWh) + znacznik czasu; nigdy „goła” liczba |
| `OfflineMessageBuffer` | encja | kolejka FIFO komunikatów zakolejkowanych w stanie `Offline` |
| `PendingCall` | VO | niezakończone żądanie: `messageId`, `action`, `sentAt`, `timeoutAt` |
| `HeartbeatSchedule` | VO | interwał otrzymany w odpowiedzi na `BootNotification` + moment następnego wysłania |
| `CorrelationId` | VO | wiąże obserwacje z przebiegiem testu i scenariuszem (§12) |

### Niezmienniki (od nich zaczynałam projekt agregatu)

1. **Jedna aktywna transakcja na `Evse`.** Druga próba startu na tym samym EVSE jest odrzucana z powodem.
2. **Nie ma transakcji bez autoryzacji.** `StartTransaction` tylko po `Authorize` zakończonym akceptacją albo po
   trafieniu w `Local Authorization List` (tryb offline).
3. **Przejścia tylko po maszynie stanów.** Brak setterów stanu; każde przejście to metoda biznesowa z warunkiem
   wstępnym i nazwanym błędem domenowym.
4. **Maksymalnie jedno niezakończone żądanie w danym kierunku** (reguła OCPP). Kolejne komunikaty wychodzące czekają
   w kolejce; naruszenie tej reguły **przez CPMS** to obserwacja `ProtocolViolationObserved`, nie nasz błąd.
5. **W stanie `Offline` nie wychodzi żaden komunikat** — wszystko ląduje w `OfflineMessageBuffer`.
6. **`seqNo` per transakcja jest monotoniczny i bez luk** (OCPP 2.0.1). Bufor opróżnia się w kolejności FIFO —
   inaczej CPMS słusznie wykryje brakujące numery, a my zgłosimy fałszywy błąd.
7. **`meterStop` ≥ `meterStart`**, a energia jest niemalejąca w czasie trwania sesji.
8. **Stan łącza ma pierwszeństwo nad stanem ładowania.** Zerwane łącze nie przerywa symulowanego ładowania
   (offline charging) — ładowarka dalej mierzy i buforuje. `[propozycja]`, potwierdzenia wymaga ekspert → O-12.
9. **Wersja protokołu jest przypięta do ładowarki na całe życie instancji.** Nie ma „przełączania” 1.6 ↔ 2.0.1
   w trakcie, bo wersje nie są zgodne. Wersja ładowarki musi być równa `Fleet.ocppVersion` — pilnuje tego
   `Fleet` (F4 w sekcji 3), bo to niezmiennik całej floty, nie jednej instancji.

### Metody biznesowe (szkic krawędzi agregatu)

`connect()` · `receiveBootResponse(status, interval)` · `plugIn(evseId)` · `authorize(idTag)` ·
`startSession(evseId, idTag)` · `reportMeterValue(evseId, reading)` · `suspendByEv(evseId)` · `resume(evseId)` ·
`stopSession(evseId, reason)` · `unplug(evseId)` · `applyLinkConditions(conditions)` · `loseLink()` · `restoreLink()` ·
`handleRemoteCommand(command)` · `reset(type)` · `flushBuffer()` · `tick(now)`.

Każda metoda zwraca **zdarzenie albo odrzucenie z powodem** (np. „EVSE zajęte”, „brak autoryzacji”, „łącze zerwane”);
publikację prowadzi serwis aplikacyjny. Wybrana konwencja: agregat zwraca wynik, serwis publikuje — jeden styl w całym
projekcie.

## 2. Maszyna stanów

### Ścieżka nominalna (§1, §16)

```
Available ──plugIn──► Preparing ──authorize+start──► Charging ──┬──► SuspendedEV ──resume──► Charging
                                                                 └──► SuspendedEVSE ─resume──► Charging
Charging ──stop──► Finishing ──unplug──► Available
```

### Ścieżka sieciowa wymuszana przez chaos (§1, §16)

```
Charging ──NETWORK_LOSS──► Offline (ładowanie trwa, komunikaty do bufora)
Offline ──network restored──► Reconnecting ──ws open──► BootPending ──Accepted──► flushBuffer ──► Charging
```

**Dwie osie, nie jedna.** `EvseOperationalState` (co robi gniazdo) i `OcppLinkState` (czy mamy łącze) są rozdzielone.
`Offline` i `Reconnecting` z opisu w CONCEPT.md to stany **łącza**, nie stany EVSE — ładowarka może być jednocześnie
`Charging` i `Offline`. Zlanie ich w jedną maszynę stanów to najprostszy sposób, by model przestał odwzorowywać
rzeczywistość (i by scenariusz „network loss w trakcie ładowania” stracił sens).

### Tłumaczenie na słowniki wersji (na krawędzi protokołu, nie w domenie)

| `EvseOperationalState` | `StatusNotification` OCPP 1.6 | `StatusNotification` OCPP 2.0.1 |
|---|---|---|
| `Available` | `Available` | `Available` |
| `Preparing` | `Preparing` | `Occupied` |
| `Charging` | `Charging` | `Occupied` (stan ładowania niesie `TransactionEvent`) |
| `SuspendedEV` | `SuspendedEV` | `Occupied` |
| `SuspendedEVSE` | `SuspendedEVSE` | `Occupied` |
| `Finishing` | `Finishing` | `Occupied` |
| `Unavailable` | `Unavailable` | `Unavailable` |
| `Faulted` | `Faulted` | `Faulted` |

`Reserved` z OCPP 1.6 pozostaje bez odwzorowania w MVP — `ReserveNow` jest poza zakresem (§16 nie wymienia rezerwacji).

## 3. Agregat `Fleet`

**Korzeń:** `FleetId`. **Granica:** rejestr floty i jej specyfikacja — **nie** stany poszczególnych ładowarek
(te są w `VirtualCharger`, odwołanie po `ChargePointId`).

| Element | Rodzaj | Uwagi |
|---|---|---|
| `FleetSpec` | VO | `size` (10–1000 w MVP), `composition` (udziały modeli), `idNamingScheme`, **`ocppVersion`** |
| `ocppVersion` | VO (pole floty) | `OCPP-1.6J` albo `OCPP-2.0.1` — **jedno źródło prawdy o wersji protokołu dla całej floty**, ustalane przy `ProvisionFleet(spec)` i niezmienne do końca życia floty (O-5) |
| `CpmsEndpoint` | VO | `wss://`/`ws://` URL, `securityProfile` (1/2/3 — MVP: 1 i 2), odnośnik do poświadczeń (nigdy sama wartość). Wersję i edycję OCPP bierze z `Fleet.ocppVersion` — **nie** powtarza jej jako własne pole, żeby nie dało się ich rozjechać |
| `ChargerRoster` | encja | lista `ChargePointId` wraz z przypisanym `ChargerModelProfileRef` |
| `FleetLifecycle` | VO (maszyna stanów) | `Requested → Provisioning → Ready → Degraded → TearingDown → TornDown` |
| `FleetSelection` | VO | predykat wyboru podzbioru + udział procentowy + `seed`; używany przez komendy scenariusza (`disconnect 30%`) |

### Niezmienniki `Fleet`

Operacje, w których są sprawdzane: `ProvisionFleet(spec)` (krawędź R5 z [mapy kontekstów](../context-map.md))
oraz `addCharger(chargePointId, modelProfileRef)` wywoływane przy zestawianiu rostera. Agregat **odrzuca** operację
z nazwanym błędem domenowym — nie koryguje jej po cichu.

1. **F1 — unikalność `ChargePointId` w ramach tej floty.** `ChargerRoster` nie może zawierać dwóch wpisów o tym samym
   `ChargePointId`; dodanie ładowarki z identyfikatorem już obecnym **w tej flocie** jest odrzucane
   (`DuplicateChargePointId`). **Zasięg niezmiennika to flota, nie CPMS pod testem** — ten sam `ChargePointId` w dwóch
   różnych flotach jest poprawny. Rozstrzygnięte 2026-10-12 (właściciel produktu, O-4); w praktyce kolizja między
   przebiegami nie powstaje, bo każdy `TestRun` ma własną efemeryczną flotę (O-3), więc globalny niezmiennik byłby
   kosztem bez odpowiadającego mu ryzyka.
2. **F2 — rozmiar w granicach limitu** (MVP 10–1000; górny limit to decyzja produktowa, nie techniczna).
3. **F3 — udziały w `composition` sumują się do 100%.**
4. **F4 — jedna wersja OCPP na całą flotę.** `Fleet` ma pole `ocppVersion` ustalane przy `ProvisionFleet(spec)`
   i niezmienne później. Dodanie `VirtualCharger`, którego `ChargerModelProfile.ocppVersion` różni się od
   `Fleet.ocppVersion`, jest **błędem** i zostaje odrzucone (`OcppVersionMismatch`) — flota nie miesza 1.6J i 2.0.1.
   Rozstrzygnięte 2026-10-12 (właściciel produktu, O-5). **Modele producentów mogą się różnić w ramach tej samej
   wersji** (vendor, model, firmware, quirki, liczba EVSE) — to zostaje bez zmian i jest jedynym dozwolonym
   wymiarem heterogeniczności floty w MVP.
5. **F5 — jeden `CpmsEndpoint` dla całej floty** (konsekwencja F4: endpoint dziedziczy wersję z pola floty).
6. **F6 — `Ready` dopiero, gdy wszystkie ładowarki są `Online`** (albo gdy minie zadany limit czasu — wtedy
   `Degraded`, co jest faktem do zgłoszenia, nie błędem).

**Rozstrzygnięte 2026-10-12 (właściciel produktu, O-3):** flota jest EFEMERYCZNA — tworzona i usuwana per `TestRun`,
bez puli trwałej/dzielonej między przebiegami w MVP. Potwierdza archetyp Accounting (pula współbieżności);
Availability (rezerwacja nazwanych zasobów) wykluczona w MVP.

**Dlaczego `Fleet` i `VirtualCharger` to dwa agregaty:** `Fleet` strzeże niezmienników wymagających natychmiastowej
spójności w obrębie składu floty (F1 unikalność identyfikatora, F2 limit rozmiaru, F4 jedna wersja OCPP) i zmienia się rzadko. `VirtualCharger` zmienia
się setki razy na sekundę. Jeden agregat na flotę 1000 instancji to gwarantowany konflikt wersji przy każdej operacji.

## 4. Agregat `ChargerModelProfile` (dane referencyjne, archetyp Product — typ)

`ChargerModelProfileId` · `vendor` · `model` · `firmwareVersion` · `ocppVersion` · `evseCount` · `connectorTypes` ·
`defaultHeartbeatInterval` · `responseTimeout` · `reconnectBackoffPolicy` · `quirks` (lista nazwanych odstępstw od
specyfikacji — **cechy jako dane z ograniczeniami**, nie kolumny i nie podklasy).

MVP `[założenie]`: dwa profile — `Generic-OCPP-1.6J` i `Generic-OCPP-2.0.1`. Profile producentów z §10 (ABB, Alfen,
Siemens) są danymi dodawanymi później; jeśli dodanie modelu wymaga zmiany kodu, model jest zły.
Wycofanie profilu zamyka jego okres ważności, **nie usuwa** go — historyczne przebiegi muszą zostać wyjaśnialne.

## 5. Zdarzenia domenowe

| Zdarzenie | Kiedy | Konsument | Odwzorowanie w OCPP |
|---|---|---|---|
| `FleetProvisioned` / `FleetReady` / `FleetDegraded` / `FleetTornDown` | cykl życia floty | Wykonanie testu | — |
| `ChargerConnected` | otwarte WebSocket | Wykonanie testu | upgrade WS z `Sec-WebSocket-Protocol` |
| `ChargerBootAccepted` / `ChargerBootRejected` / `ChargerBootPending` | odpowiedź na boot | Wykonanie testu | `BootNotification.conf` |
| `ChargerDisconnected` | łącze zamknięte (także przez `tcpReset`) | Wykonanie testu | — |
| `ChargerWentOffline` | brak odpowiedzi w limicie czasu albo zerwane łącze | Wykonanie testu | — |
| `ChargerReconnected` | ponowne `Online` + `reconnectDuration` | Wykonanie testu (próg `max_reconnect_time`) | — |
| `AuthorizationAccepted` / `AuthorizationRejected` | odpowiedź CPMS | Wykonanie testu | `Authorize.conf` (`idTagInfo.status`) |
| `ChargingSessionStarted` | transakcja rozpoczęta | Wykonanie testu | `StartTransaction` / `TransactionEvent(Started)` |
| `ChargingSessionStopped` | transakcja zakończona (+ `stopReason`) | Wykonanie testu | `StopTransaction` / `TransactionEvent(Ended)` |
| `MeterValueReported` | wysłany odczyt | Wykonanie testu | `MeterValues` |
| `EvseStateChanged` | przejście w maszynie stanów EVSE | Wykonanie testu | `StatusNotification` |
| `RemoteCommandReceived` + `RemoteCommandAccepted` / `RemoteCommandRejected` | CPMS zleca akcję | Wykonanie testu (czas odpowiedzi) | `RemoteStart/StopTransaction`, `Reset`, `TriggerMessage` |
| `ChargerResetExecuted` | wykonany reset | Wykonanie testu | `Reset` |
| `NetworkFaultInjected` / `NetworkFaultCleared` | zastosowano/zdjęto `LinkConditions` | Wykonanie testu | — (warstwa poniżej protokołu) |
| `CallTimedOut` | CPMS nie odpowiedział w limicie czasu | Wykonanie testu | brak `CallResult` |
| `ProtocolViolationObserved` | CPMS wysłał `CallError`, nieznaną akcję, drugie równoległe żądanie albo komunikat niezgodny ze specyfikacją | Wykonanie testu (**kluczowy sygnał zgodności**) | `CallError`, naruszenie reguł ramek |
| `MessageBuffered` / `BufferFlushed` | praca offline i jej koniec | Wykonanie testu | offline charging |

Każde zdarzenie nosi `ChargePointId`, `CorrelationId` i znacznik czasu w UTC. Zdarzenia o dużej częstotliwości
(`MeterValueReported`, `EvseStateChanged`) są **strumieniem/partią**, nie pojedynczymi wiadomościami integracyjnymi —
to ograniczenie dla architekta (patrz R6 w mapie kontekstów).

## 6. Polityki

| Polityka | Reguła | Źródło |
|---|---|---|
| Timeout odpowiedzi | Brak `CallResult`/`CallError` w limicie czasu (domyślnie ~30 s, parametr profilu modelu) → `CallTimedOut`, ładowarka przechodzi w `Offline` | reguła OCPP z `dom-ev-charging` |
| Ponowne łączenie | Po utracie łącza: `Reconnecting` z wykładniczym wycofaniem (parametry z profilu modelu) aż do sukcesu albo końca przebiegu | reguła OCPP |
| Powrót po reconnect | Otwarte WS → `BootNotification` → `Accepted` → opróżnienie bufora w kolejności FIFO → powrót do poprzedniego stanu operacyjnego | §1 i offline charging |
| Odrzucony boot | `Rejected` → nie wysyłamy nic poza ponowieniem po interwale z odpowiedzi; `Pending` → tylko komunikaty dozwolone przed akceptacją. `[propozycja]` — dokładne zachowanie do potwierdzenia w specyfikacji | `[niezweryfikowane]` |
| Odrzucona autoryzacja | `Authorize` odrzucony → brak transakcji, EVSE wraca do `Available` | §2 („błędne RFID”, „nieautoryzowana sesja”) |
| Ładowanie offline | Utrata łącza w trakcie `Charging` → ładowanie trwa, `MeterValues` i zdarzenia transakcji do bufora | offline charging, `[propozycja]` → O-12 |
| Heartbeat | Wysyłany w interwale z odpowiedzi na `BootNotification`; zegar ładowarki synchronizowany czasem z odpowiedzi | reguła OCPP |
| Jedno żądanie naraz | Komunikat wychodzący czeka, dopóki jest `PendingCall` | reguła OCPP |
| Wybór podzbioru floty | Komenda na procent floty rozwija się w `FleetSelection` z `seed`; wybór jest **zapisywany** razem z przebiegiem | wymóg odtwarzalności, `[propozycja]` → O-10 |
| Zwijanie floty | Flota jest zwijana zawsze — także po błędzie i po przerwaniu przebiegu (krok kompensacyjny sagi) | koszt zasobów |

## 7. Read modele

- **Tablica floty na żywo:** licznik ładowarek w każdym stanie (`Online`/`Offline`/`Charging`…), bieżąca liczba sesji.
- **Linia czasu ładowarki:** uporządkowane obserwacje jednej instancji — to jest widok z §11 (`00:04 Network
  disconnected`, `00:16 CPMS rejected connection`).
- **Przepustowość komunikatów:** liczba komunikatów na sekundę per kierunek i akcja.

Uzasadnienie CQRS: wzorce dostępu są nieporównywalne — zapis to punktowe zmiany stanu tysiąca agregatów,
odczyt to agregacje i linie czasu po milionach obserwacji.

## 8. Czego ten kontekst świadomie nie ma (YAGNI / poza MVP)

Smart Charging (`SetChargingProfile`, composite schedule — §2), rezerwacje (`ReserveNow`), awarie sprzętowe
(overtemperature, ground fault, meter failure — §2, §9), aktualizacja firmware (`UpdateFirmware`), Device Model
2.0.1 (`SetVariables`/`GetVariables`), ISO 15118 i Plug & Charge, profil bezpieczeństwa 3 (mTLS),
flota mieszanych wersji OCPP (rozstrzygnięte 2026-10-12, O-5 — niezmiennik F4 jawnie tego zabrania; mieszanie
modeli producentów w ramach jednej wersji **jest** dozwolone), modele producentów inne niż generyczne,
skala powyżej 1000 instancji.

## 9. Otwarte pytania (lokalne)
- [ ] Czy symulowane `MeterValues` mają odwzorowywać realistyczną krzywą ładowania (moc malejąca z SoC), czy wystarczy
      liniowy przyrost energii? Wpływa na wierność i na scenariusze Smart Charging w V2. → właściciel produktu / ekspert CPO
- [ ] Jakie „quirki” modeli producentów są warte odwzorowania i skąd weźmiemy ich opis (dokumentacja, zrzuty ruchu,
      ekspert)? → właściciel produktu
- [ ] Czy ładowarka ma symulować lokalną listę autoryzacji (`SendLocalList`), bez której scenariusz ładowania offline
      jest niepełny? → właściciel produktu
- [ ] Czy w MVP symulujemy pojazd (SoC, `SuspendedEV` wywoływany przez auto), czy `SuspendedEV` jest wyłącznie
      wymuszany przez krok scenariusza? Przyjęłam `[założenie]`: wyłącznie przez krok scenariusza. → właściciel produktu
- [ ] Który komponent nadaje `ChargePointId` i czy musi mieć format zgodny z konwencją EVSE ID
      (np. `PL*ABC*E12345*1`)? Zasięg unikalności jest już rozstrzygnięty (O-4: flota, nie CPMS) — otwarty zostaje
      tylko format i to, kto identyfikator nadaje. → architekt

## 10. Przekazanie
- **Dla:** solution-architect, a potem wykonawca tego kontekstu.
- **Przeczytaj:** sekcje 1–3 (agregaty i maszyna stanów) oraz 6 (polityki).
- **Zrób:** zaprojektuj port `OcppTransport` i `LinkShaper` tak, by biblioteka OCPP występowała wyłącznie w katalogu
  adaptera (reguła w CI); zaplanuj wolumen zdarzeń z sekcji 5 jako strumień, nie jako pojedyncze wiadomości.
- **NIE rób:** nie wprowadzaj flag `isOffline`/`isCharging` zamiast maszyn stanów; nie mieszaj słowników statusów
  1.6 i 2.0.1 w domenie; nie przenoś `connectorId` do modelu domenowego; nie dodawaj Smart Charging ani awarii
  sprzętowych „bo i tak będą w V2”.
