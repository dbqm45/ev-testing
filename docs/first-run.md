# Pierwszy test własnego CPMS – krok po kroku

Instrukcja dla środowiska testowego (test, QA, staging – **nigdy produkcja**). Używa gotowego pliku
[tests/qa-first-run.yaml](../tests/qa-first-run.yaml): 10 wirtualnych ładowarek i zestaw `smoke`
(połączenie, heartbeat, sesja ładowania, nieznana karta RFID, nieznana akcja OCPP), około minuty.
Nazwa „QA” w pliku nic nie zmienia – działa z każdym środowiskiem testowym.

Szerzej o tym, jak evtest łączy się z CPMS: [connecting-cpms.md](connecting-cpms.md).

## Krok 1. Zbierz informacje o CPMS

| Co | Skąd |
|---|---|
| **Adres OCPP** środowiska, np. `wss://ocpp.test.firma.com/ocpp` – tam łączą się ładowarki | zespół backendu / DevOps albo konfiguracja testowych ładowarek („Central System URL”) |
| **Wersja OCPP**: 1.6, 2.0.1 albo obie | jw.; gdy nie wiadomo, zacznij od `ocpp1.6` |
| **Logowanie ładowarek**: brak, hasło (Basic auth), TLS + hasło, certyfikaty klienta | jw. |
| **Czy CPMS przyjmuje nieznane ładowarki i karty RFID**, czy trzeba je wcześniej zarejestrować | jw. |
| **Czy środowisko jest dostępne z internetu**, czy tylko z sieci firmowej / VPN | DevOps |

## Krok 2. Zarejestruj ładowarki i karty (jeśli CPMS tego wymaga)

Plik testu używa stałych identyfikatorów – te same w każdym przebiegu, łatwe do znalezienia w CPMS:

| Co | Wartości |
|---|---|
| ID ładowarek | `EVTEST-QA-00001` … `EVTEST-QA-00010` |
| Producent / model w BootNotification | `EVTEST` / `Virtual-AC22` |
| Karty RFID | `EVTEST-RFID-1`, `EVTEST-RFID-2` |

Inne ID ustawisz w pliku: `fleet.id_prefix` (ładowarki) i `fleet.id_tags` (karty, np. testowe karty,
które już są w CPMS).

## Krok 3. Uruchom test z własnego komputera

Potrzebny jest **Docker albo Go 1.24+**. Jeśli środowisko jest tylko w sieci firmowej, włącz VPN.

```bash
git clone https://github.com/dbqm45/ev-testing && cd ev-testing

# bez logowania ładowarek:
CPMS_URL=wss://ocpp.test.firma.com/ocpp ./run.sh evtest run -f tests/qa-first-run.yaml

# z hasłem: profil 2 = TLS + hasło (wss://), profil 1 = hasło bez TLS (ws://)
CPMS_URL=wss://ocpp.test.firma.com/ocpp CPMS_SECURITY_PROFILE=2 CPMS_CP_SECRET='hasło' \
  ./run.sh evtest run -f tests/qa-first-run.yaml

# inna wersja OCPP: dodaj CPMS_PROTOCOL=ocpp2.0.1 (albo auto – wybiera CPMS)
```

| Zmienna | Znaczenie | Domyślnie |
|---|---|---|
| `CPMS_URL` | adres OCPP (wymagany) | – |
| `CPMS_PROTOCOL` | `ocpp1.6`, `ocpp2.0.1`, `auto` | `ocpp1.6` |
| `CPMS_SECURITY_PROFILE` | `0` bez logowania, `1` hasło, `2` TLS + hasło | `0` |
| `CPMS_CP_SECRET` | hasło ładowarek (profile 1 i 2) | – |

Hasło podawaj w zmiennej, nie wpisuj go do pliku w repozytorium. Profil 3 (certyfikaty klienta)
wymaga dopisania w pliku `client_ca` albo `client_cert`/`client_key` – zobacz [security.md](security.md).

Wynik: tabela w konsoli i pełny raport z osiami czasu ładowarek w `evtest-report/report.html`.

> W trybie Docker plik testu i pliki, na które wskazuje (np. certyfikat CA), muszą leżeć w katalogu
> repozytorium – tylko on jest widoczny w kontenerze. Jeśli kontener nie widzi środowiska przez VPN,
> uruchom test z Go (`go run ./cmd/evtest run -f tests/qa-first-run.yaml`).

## Krok 4. Jeśli test nie przejdzie – co poprawić

Nazwy zdarzeń widać w raporcie, na osi czasu ładowarki przy niezaliczonym sprawdzeniu.

| Co widzisz | Przyczyna | Co zrobić |
|---|---|---|
| `connect_failed`, „no such host”, „timeout” | zły adres albo brak dostępu sieciowego | sprawdź URL (czy `ws://` / `wss://`, ścieżka) i VPN |
| `auth_rejected` (HTTP 401 / 403) | CPMS wymaga hasła albo hasło jest złe | ustaw `CPMS_SECURITY_PROFILE` i `CPMS_CP_SECRET` |
| `tls_failed`, „certificate signed by unknown authority” | certyfikat środowiska z firmowego CA | dopisz w pliku pod `security:` linię `ca_file: certs/firmowe-ca.pem` (plik CA w katalogu repo; `certs/` jest w `.gitignore`) |
| `subprotocol_mismatch` | CPMS nie obsługuje wybranej wersji OCPP | `CPMS_PROTOCOL=ocpp2.0.1` albo `auto` |
| `boot_rejected` / `boot_pending` | CPMS nie zna ładowarek | zarejestruj ładowarki (krok 2) |
| `authorize_rejected` w `charging_session` | CPMS nie zna kart RFID | zarejestruj karty (krok 2) albo wpisz istniejące w `fleet.id_tags` |
| `call_error:<akcja>:<kod>` | CPMS odrzucił wiadomość OCPP | sprawdź w logach CPMS – ID wiadomości ma postać `evt….EVTEST-QA-00001.<n>` |

`authorize_invalid` **ma** dostać odrzucenie: ten scenariusz sprawdza, że CPMS odrzuca nieznaną kartę
(`INVALID-…`). Problem jest wtedy, gdy CPMS taką kartę przyjmie.

## Krok 5. Automatycznie z GitHuba

Gdy próba z komputera przechodzi, ten sam test może chodzić w workflow **evtest QA** tego
repozytorium ([.github/workflows/qa.yml](../.github/workflows/qa.yml)) – bez zmian w repozytoriach CPMS.

1. W repozytorium ev-testing: *Settings → Secrets and variables → Actions*.
   - **Variables:**
     - `CPMS_QA_URL` – adres OCPP środowiska (bez niej workflow się nie uruchamia);
     - opcjonalnie `CPMS_QA_PROTOCOL` i `CPMS_QA_SECURITY_PROFILE`.
   - **Secrets:** `CPMS_QA_CP_SECRET` – hasło ładowarek, jeśli jest.
2. *Actions → evtest QA → Run workflow* – pierwszy przebieg; można podać liczbę ładowarek i wersję
   OCPP. Później test uruchamia się sam w dni robocze rano.
3. Wynik: podsumowanie joba, artefakt `evtest-qa-report` (`report.html`, `junit.xml`,
   `result.json`) i porównanie z poprzednim udanym przebiegiem.
4. **Środowisko tylko w sieci firmowej:** runnery GitHuba go nie zobaczą. Zmień w `qa.yml`
   `runs-on: ubuntu-latest` na self-hosted runner w Waszej sieci (zapytaj DevOps, czy taki macie).

Więcej o CI, w tym o teście uruchamianym z pipeline'u CPMS: [ci.md](ci.md).

## Co dalej

- Większa flota: `--chargers 100` w komendzie albo pole *chargers* przy ręcznym uruchomieniu workflow.
- Więcej scenariuszy: zamień w pliku `suites: [smoke]` na np. `[smoke, connectivity]` albo
  `[conformance-ocpp16]`; katalog scenariuszy: [scenarios.md](scenarios.md).
- Komendy zdalne (zdalny start, reset, firmware) wymagają `target.commands` z API Waszego CPMS –
  [connecting-cpms.md](connecting-cpms.md).
