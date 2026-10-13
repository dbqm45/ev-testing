# Architektura

## Przepływ przebiegu

1. **Load** – YAML → `scenario.Definition`; rozwinięcie `${ENV}`, zestawów i scenariuszy
   biblioteki (szablony Go z parametrami), walidacja akcji.
2. **Fleet** – `fleet.New` tworzy N ładowarek z profili (wagi deterministyczne dla `seed`).
   Każda ładowarka ma własny `netfault.Link`.
3. **Bootstrap** – połączenie floty z rampą, BootNotification + StatusNotification; scenariusz
   `fleet_bootstrap` sprawdza udział online i progi.
4. **Scenariusze** – po kolei. Każda akcja działa w osobnej gorutynie startującej w `at`.
   Metryki trafiają do kolektora scenariusza (`metrics.Hub.BeginScope`) i globalnego.
5. **Ewaluacja** – oczekiwania (podczas scenariusza), progi (po scenariuszu), test powrotu
   floty (izolacja). Dla niezaliczonych sprawdzeń dołączane są osie czasu do 3 ładowarek.
6. **Raport** – konsola, `result.json`, `junit.xml`, `report.html`; kod wyjścia dla CI.

## Wirtualna ładowarka (`internal/charger`)

- Jedna gorutyna `Run` na ładowarkę + gorutyny połączenia (odczyt, ping, boot/heartbeat) i sesji.
- OCPP 1.6 pozwala na jedno oczekujące wywołanie w każdą stronę – `callMu` serializuje wywołania.
- **Kolejka offline**: StartTransaction / MeterValues / StopTransaction wysłane bez połączenia
  (lub utracone w trakcie) trafiają do kolejki i są dostarczane w kolejności po następnym
  `BootNotification Accepted`. Transakcja rozpoczęta offline dostaje lokalne ID, a późniejsze
  komunikaty są uzupełniane prawdziwym `transactionId` z odpowiedzi.
- Reconnect: wykładniczy backoff z jitterem (`reconnect_min..max`), reset po udanym połączeniu.
- Wykrywanie martwego połączenia: WebSocket ping co `ping_interval`, read deadline 2×ping+5s.
- Zdarzenia (ring buffer 512 wpisów) są źródłem oczekiwań i osi czasu w raportach.
- ID wiadomości OCPP `run.charger.seq` działa jak correlation ID – można je odnaleźć w logach CPMS.

## Wstrzykiwanie awarii sieci (`internal/netfault`)

`Link.Dial` zastępuje dialer WebSocket i opakowuje `net.Conn`:

- **latency/jitter/bandwidth** – opóźnienie w `Read`/`Write` (połowa RTT na kierunek),
- **packet loss** – TCP ukrywa utratę pakietów, więc modelowana jest jako retransmisje z RTO 200 ms ×2,
- **blackhole / silent down** – I/O blokuje się do zmiany warunków lub deadline'u (jak prawdziwy
  TCP przy zgubionych pakietach),
- **silent down** zachowuje gniazdo po stronie CPMS jako „zombie”: CPMS dalej widzi połączenie;
  dopiero gdy po powrocie sieci wyśle dane, dostaje RST – dokładnie jak w rzeczywistości.
  To odsłania błędy typu „CPMS odrzuca nowe połączenie, bo stare wciąż jest zarejestrowane”.
- **DNS/TLS failure, down** – błąd przy nawiązywaniu połączenia, **tcp_reset** – RST (SO_LINGER=0).

`evtest proxy` używa tego samego mechanizmu jako proxy TCP z API HTTP – dla prawdziwych ładowarek.
Na kolejnym etapie ten sam interfejs można zrealizować przez `tc netem`/Toxiproxy/eBPF.

## Metryki

`metrics.Hub` – kolektor globalny + kolektor bieżącego scenariusza. Histogramy z próbkowaniem
rezerwuarowym (20k próbek) dają p50/p95/p99, licznik i max dokładnie. Per akcja OCPP: wysłane,
OK, CALLERROR, timeout, utracone przez zerwanie połączenia. Dodatkowo czas reconnectu i czas
startu sesji. `--metrics-addr` wystawia to w formacie Prometheus na żywo.

## Mock CPMS (`internal/mockcpms`)

Referencyjny Central System 1.6J: walidacja wymaganych pól, autoryzacja (`INVALID*`, `BLOCKED*`,
`EXPIRED*` odrzucane), transakcje, REST API (`/api/chargers/{id}/{remote-start|remote-stop|reset|
unlock|charging-profile|clear-charging-profile|trigger|configuration|availability}`), `/metrics`.
Flagi błędów (`--slow`, `--error-rate`, `--drop`, `--reject-duplicate`, `--max-connections`,
`--lenient`) pozwalają pokazać, jak platforma wykrywa regresje.

## Skalowanie

Ładowarka to kilka gorutyn i jedno połączenie TCP – pojedynczy proces obsługuje dziesiątki tysięcy
ładowarek (limit to zwykle `ulimit -n` i porty efemeryczne). Dla 50k–100k planowany jest tryb
rozproszony: koordynator + workery, każdy z fragmentem floty (patrz roadmapa).
