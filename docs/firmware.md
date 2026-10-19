# Aktualizacja firmware

Wirtualne ładowarki obsługują `UpdateFirmware` w OCPP 1.6 i 2.0.1 – od pobrania pliku przez
instalację i restart po raport `Installed` z nową wersją w `BootNotification`. Awarie aktualizacji
można wstrzykiwać, więc rollout firmware staje się kolejnym testem chaos dla CPMS.

## Przebieg

1. CPMS wysyła `UpdateFirmware` (1.6: `location`, `retrieveDate`, `retries`, `retryInterval`;
   2.0.1: `requestId`, `firmware.location`, `retrieveDateTime`, opcjonalnie `installDateTime`).
   2.0.1 odpowiada `Accepted` (albo `AcceptedCanceled`, gdy przerywa wcześniejszą aktualizację).
2. O czasie `retrieveDate` ładowarka pobiera plik:
   - adres `http(s)://` jest **naprawdę pobierany** – przez łącze ładowarki, więc awarie sieci
     (`disconnect`, `bandwidth`, `packet_loss`…) działają też na pobieranie, a serwer plików CPMS
     dostaje realny ruch; przy `wss`/`https` obowiązuje `target.security.ca_file`;
   - inne schematy (`ftp://` itd.) są symulowane (`firmware_download_time`, domyślnie 2 s).
   Nieudane pobranie → `DownloadFailed` i ponowienia co `retryInterval` (`retries` razy).
3. `Downloaded`, potem instalacja – **dopiero gdy żadna sesja ładowania nie trwa** (status
   `InstallScheduled` w 2.0.1, zdarzenie `firmware_install_waiting`); trwa `firmware_install_time`
   (domyślnie 3 s).
4. `Installing` → restart (`InstallRebooting` w 2.0.1, `BootNotification` z `reason: FirmwareUpdate`)
   → po ponownym przyjęciu przez CPMS `Installed`. Nowa wersja (`firmwareVersion` w BootNotification,
   `Controller.FirmwareVersion` w modelu urządzenia 2.0.1) pochodzi z nazwy pliku, np.
   `.../ac22-2.2.0.bin` → `2.2.0`.

Statusy wysyłane są w `FirmwareStatusNotification` (1.6 dostaje tylko statusy, które zna).
`TriggerMessage` `FirmwareStatusNotification` wysyła bieżący status.

Zdarzenia: `command:update_firmware`, `firmware:<Status>` (każdy status), `firmware_downloaded`,
`firmware_install_waiting`, `firmware_updated` (sukces), `firmware_failed` (porażka – pobieranie,
podpis, instalacja albo „bricked”), `firmware_bricked`.

## Awarie (`firmware_fault`)

```yaml
- at: 0s
  action: firmware_fault
  fault: install_failed      # download_failed | invalid_signature | install_failed | bricked
  percentage: 10%
  duration: 60s              # potem awaria jest zdejmowana (albo action: clear_firmware_fault)
```

| Awaria | Zachowanie |
|---|---|
| `download_failed` | każda próba pobrania kończy się `DownloadFailed` |
| `invalid_signature` | po pobraniu `InvalidSignature` (2.0.1), bez instalacji |
| `install_failed` | `InstallationFailed`, stara wersja zostaje, bez restartu |
| `bricked` | ładowarka restartuje się i **nie wraca**, dopóki awaria nie zostanie zdjęta; potem startuje ze starą wersją i zgłasza `InstallationFailed` |

## Scenariusze

| Scenariusz | Co sprawdza |
|---|---|
| `firmware_update` (FW-001) | aktualizacja części floty kończy się `Installed` z nową wersją |
| `firmware_install_failure` (FW-002) | nieudana instalacja jest zgłaszana, ładowarki działają dalej |
| `firmware_bricked` (FW-003) | część rolloutu nie wraca; CPMS widzi je offline i przyjmuje po odzyskaniu |
| `firmware_update_during_charging` (FW-004) | instalacja czeka na koniec sesji, transakcja nie jest przerywana |

Wszystkie wymagają komendy `update_firmware` w `target.commands`, która w CPMS uruchamia aktualizację
dla `{{.ChargerID}}`, np.:

```yaml
target:
  commands:
    update_firmware:
      method: POST
      url: https://cpms/api/chargers/{{.ChargerID}}/firmware
      body: '{"location":"https://fw.cpms/ac22-2.2.0.bin"}'
```

Zestaw `firmware`: `suites: [firmware]`. Po każdym scenariuszu silnik czeka, aż aktualizacje się
zakończą (test powrotu floty), żeby restart nie wpadł w następny scenariusz.

## Mock CPMS

- `POST /api/chargers/{id}/firmware` – `{"version":"2.2.0"}` (plik serwowany przez mocka) albo
  `{"location":"..."}`; mock prosi o 3 ponowienia co 5 s.
- `GET /firmware/{nazwa}` – plik o rozmiarze `--firmware-size` (domyślnie 128 KiB);
  `--firmware-error-rate 20%` psuje część pobrań (HTTP 500).
- `GET /api/chargers` pokazuje `firmware` (z BootNotification) i `firmware_status`;
  `mockcpms_firmware_downloads_total` liczy pobrania.
