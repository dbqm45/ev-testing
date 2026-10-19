# Protokoły: OCPP 1.6J, OCPP 2.0.1 i tryb `auto`

Wirtualna ładowarka ma jeden model zachowania (złącza, sesje, awarie, limity mocy, kolejka
offline) i **adapter protokołu**, który tłumaczy ten model na wiadomości konkretnej wersji OCPP.
Wersja jest wybierana dla każdego połączenia w negocjacji subprotokołu WebSocket – tak jak robią
to prawdziwe ładowarki. Dzięki temu te same scenariusze z biblioteki działają z 1.6 i 2.0.1,
a flota może mieszać wersje.

## Jak wybrać protokół

Trzy poziomy, od najbardziej ogólnego:

```yaml
target:
  url: wss://cpms.staging.example.com/ocpp
  protocol: ocpp1.6        # domyślnie; albo ocpp2.0.1, albo auto

fleet:
  defaults:
    protocol: auto         # opcjonalnie: dla wszystkich modeli
  models:
    - profile: generic-ac-22
      weight: 60
      protocol: ocpp1.6    # starsze ładowarki AC
    - profile: generic-dc-150
      weight: 30
      protocol: ocpp2.0.1  # nowe HPC
    - profile: generic-ac-11
      weight: 10
      protocol: auto       # „niech CPMS wybierze”
```

Pierwszeństwo: `models[].protocol` > `fleet.defaults.protocol` > `target.protocol`.

| Wartość | Co ładowarka oferuje w handshake (`Sec-WebSocket-Protocol`) | Co mówi |
|---|---|---|
| `ocpp1.6` | `ocpp1.6` | OCPP 1.6J |
| `ocpp2.0.1` | `ocpp2.0.1` | OCPP 2.0.1 |
| `auto` | `ocpp2.0.1, ocpp1.6` | to, co wybierze CPMS |

**Który wariant kiedy?**

- **Jedna wersja w całym teście** (`target.protocol`) – test zgodności konkretnej wersji, np. przed
  włączeniem 2.0.1 na produkcji. Najprostsze i najczytelniejsze w raportach.
- **Flota mieszana** (`models[].protocol`) – odwzorowanie prawdziwej floty, w której stare
  ładowarki mówią 1.6, a nowe 2.0.1. Sprawdza, czy CPMS obsługuje obie wersje jednocześnie
  (wspólne kolejki, baza, API, wydajność).
- **`auto`** – sprawdza samą negocjację: czy CPMS wybiera wersję, której się spodziewasz, i czy
  działa po nią „cokolwiek wybierze”. Dobre do szybkiego sprawdzenia nieznanego CPMS.

W raporcie pole `protocol` zawiera wersje, którymi faktycznie rozmawiała flota (np.
`ocpp1.6, ocpp2.0.1`), a `protocols` – liczbę ładowarek na wersję. Klucze `models` zawierają
skonfigurowany protokół modelu. Akcje scenariusza można zawęzić selektorem
`protocol: ocpp2.0.1` (wersja wynegocjowana), np. awaria sprzętu tylko na ładowarkach 2.0.1.

Zdarzenia: `connected` ma w szczegółach wynegocjowaną wersję; `subprotocol_mismatch` oznacza, że
CPMS nie wybrał żadnej z oferowanych wersji (ładowarka wtedy próbuje swojej preferowanej).

## Co adapter robi w każdej wersji

| Zachowanie ładowarki | OCPP 1.6J | OCPP 2.0.1 |
|---|---|---|
| rejestracja | `BootNotification` (chargePointVendor/Model) | `BootNotification` (chargingStation, `reason`: PowerUp / RemoteReset / LocalReset / Triggered) |
| status złącza | `StatusNotification` z każdym statusem i `errorCode` | `StatusNotification` (`Available/Occupied/Reserved/Unavailable/Faulted`) tylko przy zmianie statusu widocznego w 2.0.1; każde złącze to osobne EVSE (`evseId` = nr złącza, `connectorId` = 1) |
| awaria sprzętu | `errorCode` w StatusNotification | `Faulted` + `NotifyEvent` (komponent `Connector`, zmienna `Problem`, `techCode` = kod błędu) |
| autoryzacja | `Authorize` (idTag) | `Authorize` (idToken typu ISO14443) |
| start transakcji | `StartTransaction`; ID nadaje CPMS (offline: uzupełniane po dostarczeniu) | `TransactionEvent Started`; ID (UUID) generuje ładowarka, `seqNo`, `offline: true` dla zdarzeń z czasu bez sieci |
| pomiary | `MeterValues` | `TransactionEvent Updated` (`MeterValuePeriodic`) |
| zmiana stanu ładowania | tylko StatusNotification | `TransactionEvent Updated` (`ChargingStateChanged`: Charging / SuspendedEV / SuspendedEVSE) |
| koniec transakcji | `StopTransaction` (reason) | `TransactionEvent Ended` (`stoppedReason`, `triggerReason`) |
| zdalny start / stop | `RemoteStartTransaction` / `RemoteStopTransaction` | `RequestStartTransaction` (z `remoteStartId`) / `RequestStopTransaction` |
| reset | `Reset` Soft / Hard | `Reset` OnIdle / Immediate (reset pojedynczego EVSE: `Rejected`) |
| odblokowanie złącza | `UnlockConnector` (kończy sesję) | `UnlockConnector` (`OngoingAuthorizedTransaction`, gdy trwa transakcja) |
| smart charging | `SetChargingProfile`, `ClearChargingProfile`, `GetCompositeSchedule` | to samo w schemacie 2.0.1 (`ChargingStationMaxProfile`, `TxDefaultProfile`, `TxProfile`) |
| konfiguracja | `GetConfiguration` / `ChangeConfiguration` | `GetVariables` / `SetVariables` (patrz niżej) |
| aktualizacja firmware | `UpdateFirmware` → `FirmwareStatusNotification` | to samo (+ `requestId`, `installDateTime`, statusy `DownloadScheduled`, `InstallScheduled`, `InstallRebooting`, `InvalidSignature`) – [firmware.md](firmware.md) |
| bezpieczeństwo | Security Profiles 1–3, `AuthorizationKey`, `SecurityEventNotification` | Security Profiles 1–3, `SecurityCtrlr.BasicAuthPassword`, `SecurityEventNotification` – [security.md](security.md) |
| raport modelu urządzenia | – (`GetConfiguration` zwraca wszystkie klucze) | `GetBaseReport` / `GetReport` → `NotifyReport` (patrz niżej) |
| pozostałe | `TriggerMessage`, `ChangeAvailability`, `ClearCache`, `GetLocalListVersion`, `DataTransfer` | to samo w schemacie 2.0.1 |
| nieobsługiwane akcje | `CALLERROR NotImplemented` | `CALLERROR NotImplemented` |
| błędna ramka | `FormationViolation` | `FormatViolation` |

## Model urządzenia (Device Model, OCPP 2.0.1)

Ładowarka 2.0.1 ma jeden model urządzenia, z którego korzystają `GetVariables`, `SetVariables`,
`GetBaseReport` i `GetReport`:

| Komponent | Zmienne | Zapis |
|---|---|---|
| `ChargingStation` | `Model`, `VendorName`, `AvailabilityState`, `Available`, `Problem`, `SupplyPhases` | – |
| `Controller` | `FirmwareVersion`, `SerialNumber` | – |
| `EVSE` (każde złącze ładowarki = jedno EVSE) | `AvailabilityState`, `Available`, `Problem`, `SupplyPhases`, `Power` (W, `maxLimit` = moc modelu) | – |
| `Connector` (EVSE *n*, złącze 1) | `AvailabilityState`, `Available`, `Problem`, `ConnectorType` (`cType2` / `cCCS2`) | – |
| `OCPPCommCtrlr` | `HeartbeatInterval`, `WebSocketPingInterval`, `MessageTimeout` | dwie pierwsze |
| `SampledDataCtrlr` | `Enabled`, `TxUpdatedInterval`, `TxUpdatedMeasurands` | dwie ostatnie |
| `AuthCtrlr` | `Enabled`, `AuthorizeRemoteStart`, `LocalAuthorizeOffline` | dwie ostatnie |
| `TxCtrlr` | `EVConnectionTimeOut`, `StopTxOnInvalidId` | obie |
| `SmartChargingCtrlr` | `Enabled`, `RateUnit` | – |
| `DeviceDataCtrlr` | `ItemsPerMessage` (instancje `GetReport`, `GetVariables`, `SetVariables`; 20) | – |

Wartości są bieżące: `AvailabilityState`/`Problem` odzwierciedlają awarie i dostępność złączy,
`Power` – aktywny limit smart charging. Zmienne EVSE i złącza trzeba adresować z `evse.id`
(i `connectorId` dla `Connector`), tak jak wymaga specyfikacja.

- `GetVariables`: `UnknownComponent` / `UnknownVariable` dla nieznanych, `NotSupportedAttributeType`
  dla atrybutu innego niż `Actual`.
- `SetVariables`: zmienne tylko do odczytu → `Rejected`; `WebSocketPingInterval` → `RebootRequired`.
- `GetBaseReport`: `FullInventory` (wszystko), `ConfigurationInventory` (zmienne zapisywalne),
  `SummaryInventory` (`AvailabilityState`, `Available`, `Problem`); inna wartość → `NotSupported`.
- `GetReport`: filtr `componentVariable` (komponent, opcjonalnie EVSE i zmienna) i `componentCriteria`
  (komponenty, których zmienna `Active`/`Available`/`Enabled`/`Problem` ma wartość `true`); pusty wynik
  → `EmptyResultSet` bez raportu.
- Raport wysyłany jest po odpowiedzi jako seria `NotifyReport` po 20 zmiennych (`seqNo` od 0, `tbc`
  w każdej poza ostatnią). Prośba o raport zaraz po `BootNotification` (częsta w CSMS) jest
  obsługiwana – ładowarka czeka z raportem, aż zakończy start.
- Zdarzenia: `command:get_report` (prośba dotarła), `report_sent` (wszystkie części przyjęte przez
  CSMS), `report_failed` (CSMS odrzucił którąś część albo nie odpowiedział).

## Scenariusze niezależne od wersji

Scenariusze sprawdzają zdarzenia ładowarki, a nie nazwy wiadomości, więc biblioteka działa z obiema
wersjami. Komendy CPMS są dostępne w dwóch postaciach:

- `received:<Akcja>` – nazwa wiadomości na drucie (`received:RemoteStartTransaction` w 1.6,
  `received:RequestStartTransaction` w 2.0.1),
- `command:<nazwa>` – to samo bez względu na wersję: `command:remote_start`, `command:remote_stop`,
  `command:reset`, `command:unlock`, `command:charging_profile`, `command:clear_charging_profile`,
  `command:availability`, `command:trigger`, `command:configuration`, `command:get_report` (2.0.1).

Scenariusze z biblioteki używają `command:*`. Statusy w oczekiwaniach (`status: Charging`) są
statusami ładowarki w słownictwie 1.6 (bardziej szczegółowym) również przy 2.0.1.

Progi per akcja dotyczą nazw wiadomości: w 2.0.1 start, pomiary i koniec transakcji to
`TransactionEvent` (np. `actions: { TransactionEvent: { max_latency_p95: 300ms } }`).
Biblioteka ma progi dla obu wersji; progi bez danych są pomijane.

Zestawy `conformance-ocpp16` i `conformance-ocpp201` zawierają te same scenariusze – uruchom
zestaw z `target.protocol` ustawionym na wersję, którą certyfikujesz.

## Komendy CPMS a ID transakcji

W 2.0.1 ID transakcji to tekst (UUID), w 1.6 liczba. W szablonach `target.commands` zmienna
`{{.TransactionID}}` ma właściwą wartość dla obu wersji; w JSON dla 2.0.1 trzeba ją wziąć
w cudzysłów:

```yaml
remote_stop:
  url: https://cpms/api/chargers/{{.ChargerID}}/stop
  body: '{"transactionId":"{{.TransactionID}}"}'
```

Mock CPMS akceptuje obie postaci.

## Mock CPMS

`evtest mock-cpms` obsługuje obie wersje i wybiera pierwszą z listy `--protocols`, którą oferuje
ładowarka (domyślnie `ocpp2.0.1,ocpp1.6`). `--protocols ocpp1.6` udaje CPMS tylko 1.6 – dobre do
sprawdzenia, czy flota `auto` poprawnie schodzi do 1.6. REST API (`/api/chargers/{id}/...`) jest
wspólne – mock tłumaczy komendę na wersję, którą mówi dana ładowarka. `GET /api/chargers` pokazuje
wynegocjowany protokół każdej ładowarki i podsumowanie jej ostatniego raportu modelu urządzenia
(`report`: liczba zmiennych, wiadomości, komponenty, czy raport jest kompletny). Komenda REST
`report` wysyła `GetBaseReport` (`{"type":"FullInventory"}`; dla 1.6 – `GetConfiguration`), a flaga
`--base-report-on-boot` każe mockowi prosić o raport zaraz po `BootNotification`, jak robi wiele CSMS.

## Ograniczenia (świadome uproszczenia)

- 2.0.1: brak zarządzania certyfikatami przez OCPP (`SignCertificate`, `InstallCertificate`…),
  monitoringu zmiennych (`SetVariableMonitoring`, `NotifyEvent` z monitorów), rezerwacji, lokalnej
  listy autoryzacji, logów diagnostycznych, kosztów (`CostUpdated`).
  Ładowarka po każdym połączeniu wysyła `BootNotification` (także po samej utracie sieci).
- Flota mieszana działa w jednym przebiegu, ale porównanie `compare` dwóch przebiegów z różnymi
  wersjami porównuje też różne nazwy akcji (`StartTransaction` vs `TransactionEvent`).
- OCPP 2.1 – planowane na tym samym interfejsie adaptera.

## Roaming (OCPI) – plan

Roaming to inna warstwa niż protokół ładowarki: OCPI łączy CPMS z partnerami (eMSP, huby), a nie
ładowarkę z CPMS. Dlatego nie będzie wartością `protocol` floty, tylko osobną sekcją definicji
testu (np. `roaming:` z wirtualnym partnerem eMSP/CPO, tokenami i oczekiwaniami na CDR, sesje
i taryfy). Scenariusze łączące oba światy – np. „kierowca z kartą partnera ładuje na ładowarce
2.0.1, CPMS wysyła sesję i CDR do partnera” – będą używać tej samej floty i tych samych zdarzeń.
