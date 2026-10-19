# Bezpieczeństwo: Security Profiles 1–3 (TLS, hasła, certyfikaty)

Produkcyjne CPMS prawie nigdy nie przyjmują ładowarek przez gołe `ws://`. OCPP definiuje trzy
profile bezpieczeństwa (OCPP 2.0.1 część 2 A00, w 1.6 – *Security Whitepaper*); `evtest` obsługuje
wszystkie trzy w obu wersjach protokołu.

| Profil | Połączenie | Uwierzytelnienie ładowarki | Uwierzytelnienie CPMS |
|---|---|---|---|
| 0 (domyślnie) | `ws://` lub `wss://` | brak (ew. własne `target.headers`) | certyfikat serwera przy `wss://` |
| 1 | `ws://` | HTTP Basic: użytkownik = ID ładowarki, hasło | – |
| 2 | `wss://` (TLS ≥ 1.2) | HTTP Basic | certyfikat serwera |
| 3 | `wss://` (TLS ≥ 1.2) | certyfikat klienta (CN = ID ładowarki) | certyfikat serwera |

## Konfiguracja

```yaml
target:
  url: wss://cpms.staging.example.com/ocpp
  security:
    profile: 2
    password: "{{.ChargerID}}-${CPMS_CP_SECRET}"  # szablon Go: hasło per ładowarka
    ca_file: certs/staging-ca.pem                 # CA certyfikatu serwera CPMS (domyślnie systemowe)
    # insecure_skip_verify: true                  # tylko do debugowania – wyłącza sprawdzanie certyfikatu
    # server_name: ocpp.internal                  # gdy nazwa w certyfikacie ≠ host z URL
```

Profil 3 – certyfikat klienta dla każdej ładowarki:

```yaml
  security:
    profile: 3
    ca_file: certs/staging-ca.pem
    # a) evtest sam wystawia certyfikat każdej ładowarce z Twojego testowego CA
    #    (CN = ID ładowarki, O = organization) – CPMS musi ufać temu CA:
    client_ca: { cert: certs/ca.pem, key: certs/ca-key.pem }
    organization: "ACME CPO"
    # b) albo gotowe pliki per ładowarka:
    # client_cert: certs/{{.ChargerID}}.pem
    # client_key:  certs/{{.ChargerID}}-key.pem
```

`ca_file` jest też używany przez komendy HTTP do API CPMS (`target.commands`, `provision`) – środowiska
testowe zwykle mają jedno prywatne CA dla OCPP i API.

### Certyfikaty testowe

```bash
evtest certs --out certs                       # ca.pem, ca-key.pem, server.pem, server-key.pem
evtest certs --out certs --hosts cpms.local,10.0.0.5
```

Certyfikat serwera przyda się dla mocka (niżej) albo testowej instancji CPMS. Klucz `ca-key.pem`
podpisuje certyfikaty ładowarek – trzymaj go poza repozytorium.

## Co ładowarka robi w każdym profilu

- **Basic auth** w nagłówku handshake WebSocket (`Authorization: Basic base64(ID:hasło)`).
- **TLS**: weryfikacja certyfikatu CPMS (łańcuch + nazwa hosta), TLS ≥ 1.2, w profilu 3 certyfikat klienta.
- **Zdarzenia**: `auth_rejected` (CPMS odpowiedział 401/403 – złe hasło, certyfikat innej ładowarki),
  `tls_failed` (certyfikat CPMS niezaufany lub błędny, nieudany handshake), `password_changed`
  (nowe hasło od CPMS), `password_set` (zmiana lokalna akcją `set_password`), `security_event:<typ>`.
- **SecurityEventNotification** (tylko gdy profil ≥ 1 – CPMS bez rozszerzenia bezpieczeństwa
  odpowiedziałby `NotImplemented`): `InvalidCsmsCertificate` po odrzuconym certyfikacie CPMS,
  `ResetOrReboot` po restarcie, `ReconfigurationOfSecurityParameters` po zmianie hasła. Zdarzenia
  z czasu bez połączenia są wysyłane po ponownym połączeniu.
- **Zmiana hasła przez CPMS** (rotacja): 2.0.1 `SetVariables` `SecurityCtrlr.BasicAuthPassword`,
  1.6 `ChangeConfiguration` `AuthorizationKey` (hasło zapisane szesnastkowo). Hasło musi mieć 16–40
  znaków (inaczej `Rejected`). Ładowarka potwierdza, rozłącza się i łączy z nowym hasłem.
- **Model urządzenia 2.0.1**: `SecurityCtrlr.SecurityProfile`, `Identity`, `OrganizationName`
  (tylko odczyt) i `BasicAuthPassword` (tylko zapis – nigdy nie jest zwracane). W 1.6 klucz
  konfiguracji `SecurityProfile` (tylko odczyt); `AuthorizationKey` nie jest zwracany przez
  `GetConfiguration`.

## Scenariusze

| Scenariusz | Co sprawdza | Wymaga |
|---|---|---|
| `basic_auth_rejected` (SEC-001) | ładowarki ze złym hasłem dostają 401 i zostają offline; z poprawnym wracają | profil 1 lub 2 |
| `password_rotation` (SEC-002) | CPMS zmienia hasło, ładowarki łączą się z nowym i są przyjęte | profil 1 lub 2, komenda `set_password` |

Scenariusz z `security_profiles: [1, 2]` jest pomijany (`SKIP`), gdy test używa innego profilu.
Akcja `set_password` (`password`, opcjonalnie `duration` – potem wraca stare hasło) zmienia hasło
lokalnie, np. by sprawdzić reakcję CPMS na błędne dane logowania.

> **Uwaga:** `password_rotation` zmienia hasło po stronie CPMS na stałe. Na prawdziwym CPMS kolejny
> przebieg z hasłem z YAML zostanie odrzucony – przywróć hasła po teście albo uruchamiaj ten scenariusz
> tylko na środowisku, które jest resetowane.

`target.commands.set_password` powinno wywołać w CPMS zmianę hasła dla ładowarki `{{.ChargerID}}`
(dla mocka: `POST /api/chargers/{{.ChargerID}}/password`, nowe hasło losowe albo z `{"password": "..."}`).

Zestaw `security` uruchamia oba scenariusze: `suites: [security]`.

## Mock CPMS z TLS

```bash
evtest certs --out certs
# profil 2: wss + Basic auth (hasło {id} = ID ładowarki)
evtest mock-cpms --addr :9443 --tls-cert certs/server.pem --tls-key certs/server-key.pem --password '{id}-evtest-pass'
# profil 3: certyfikaty klienta podpisane przez certs/ca.pem, CN musi być ID ładowarki
evtest mock-cpms --addr :9443 --tls-cert certs/server.pem --tls-key certs/server-key.pem --client-ca certs/ca.pem
```

Mock odrzuca złe hasło (401) i certyfikat innej ładowarki (403), zapamiętuje hasła zmienione komendą
`password` i pokazuje zdarzenia bezpieczeństwa w `GET /api/chargers` (`security_events`).
Metryka `mockcpms_auth_failures_total` liczy odrzucone połączenia.

Gotowe demo: `npm run demo:secure` (flota mieszana 1.6 + 2.0.1, profil 2) albo
`./run.sh demo --security 3`.

## Czego jeszcze nie ma

- Zarządzanie certyfikatami przez OCPP: `SignCertificate` / `CertificateSigned`, `InstallCertificate`,
  `GetInstalledCertificateIds`, `DeleteCertificate` (odnowienie certyfikatu ładowarki przez CPMS).
- Podpisane aktualizacje firmware w 1.6 (`SignedUpdateFirmware`) i weryfikacja podpisu w 2.0.1
  (zamiast tego jest wstrzykiwalna awaria `invalid_signature`, patrz [firmware.md](firmware.md)).
- Zmiana profilu bezpieczeństwa w trakcie testu (`NetworkConnectionProfiles`).
