# FAQ

- [Co testuje evtest?](#co-testuje-evtest)
- [Czego evtest nie testuje?](#czego-evtest-nie-testuje)
- [Jak sprawdzić, jak CPMS zachowa się przy milionie ładowarek?](#jak-sprawdzić-jak-cpms-zachowa-się-przy-milionie-ładowarek)
- [Ile ładowarek obsłuży jedna instancja evtest?](#ile-ładowarek-obsłuży-jedna-instancja-evtest)
- [Dlaczego miliona nie da się uruchomić z jednej maszyny?](#dlaczego-miliona-nie-da-się-uruchomić-z-jednej-maszyny)
- [Czy da się już teraz rozłożyć flotę na kilka maszyn?](#czy-da-się-już-teraz-rozłożyć-flotę-na-kilka-maszyn)
- [Na co uważać przy teście bardzo dużej floty?](#na-co-uważać-przy-teście-bardzo-dużej-floty)
- [Jak dojść do testu na milion ładowarek krok po kroku?](#jak-dojść-do-testu-na-milion-ładowarek-krok-po-kroku)
- [Jakie wersje OCPP obsługuje evtest?](#jakie-wersje-ocpp-obsługuje-evtest)
- [Jak wybrać protokół dla testu?](#jak-wybrać-protokół-dla-testu)
- [Jak przetestować jedną wersję OCPP?](#jak-przetestować-jedną-wersję-ocpp)
- [Jak zdefiniować flotę mieszaną (1.6 + 2.0.1)?](#jak-zdefiniować-flotę-mieszaną-16--201)
- [Jak działa `auto` i kiedy go używać?](#jak-działa-auto-i-kiedy-go-używać)
- [Jak zmienić protokół bez edycji pliku YAML?](#jak-zmienić-protokół-bez-edycji-pliku-yaml)
- [Skąd wiem, jakim protokołem faktycznie rozmawiała flota?](#skąd-wiem-jakim-protokołem-faktycznie-rozmawiała-flota)
- [Czy scenariusze trzeba pisać osobno dla 1.6 i 2.0.1?](#czy-scenariusze-trzeba-pisać-osobno-dla-16-i-201)
- [Co zmienić w komendach CPMS i progach przy 2.0.1?](#co-zmienić-w-komendach-cpms-i-progach-przy-201)
- [Gdzie w tym wszystkim jest roaming (OCPI)?](#gdzie-w-tym-wszystkim-jest-roaming-ocpi)
- [Jak przetestować CPMS, który wymaga TLS, haseł albo certyfikatów?](#jak-przetestować-cpms-który-wymaga-tls-haseł-albo-certyfikatów)
- [Jak przetestować aktualizacje firmware?](#jak-przetestować-aktualizacje-firmware)

## Co testuje evtest?

`evtest` testuje **CPMS** – backend zarządzający ładowarkami – **z zewnątrz, jak czarną
skrzynkę**: udaje ładowarki i sprawdza, jak CPMS na nie reaguje. Nie dotyka kodu CPMS i nie musi
go znać (jak to działa: [connecting-cpms.md](connecting-cpms.md)).

| Obszar | Pytanie, na które odpowiada |
|---|---|
| **Zgodność z OCPP** | Czy CPMS poprawnie obsługuje protokół: rejestrację, heartbeat, autoryzację RFID, sesje, pomiary, błędne wiadomości? |
| **Komendy zdalne** | Czy zdalny start/stop, reset, odblokowanie wysłane z CPMS docierają i działają? |
| **Odporność na awarie** | Co się dzieje przy utracie sieci, opóźnieniach, utracie pakietów, awariach sprzętu ładowarek, restarcie CPMS? Czy dane z okresu offline nie giną? |
| **Wydajność / obciążenie** | Ile ładowarek CPMS wytrzyma? Jak rosną czasy odpowiedzi? Gdzie jest punkt załamania? |
| **Regresje** | Czy nowa wersja CPMS jest wolniejsza lub bardziej zawodna od poprzedniej (`evtest compare`)? |

## Czego evtest nie testuje?

- firmware'u prawdziwych ładowarek (wirtualne ładowarki to symulacja, nie konkretne urządzenia),
- interfejsu użytkownika CPMS,
- wnętrza logiki biznesowej (np. naliczania opłat) i bazy danych bezpośrednio – widzi je tylko
  pośrednio, przez odpowiedzi OCPP i API CPMS.

## Jak sprawdzić, jak CPMS zachowa się przy milionie ładowarek?

Trzeba **zasymulować milion ładowarek i wpuścić je do CPMS** – każda wirtualna ładowarka otwiera
własne połączenie WebSocket do CPMS, dokładnie jak prawdziwa stacja. `evtest` robi to już teraz;
wyzwaniem jest skala: milion połączeń wymaga **rozłożenia floty na wiele maszyn** (patrz niżej),
a CPMS musi działać w środowisku o rozmiarze zbliżonym do produkcji.

## Ile ładowarek obsłuży jedna instancja evtest?

- Sprawdzone: **1000 ładowarek** w jednym procesie działało bez problemu.
- Szacunek (jeszcze niezmierzony): na jednej mocnej maszynie **dziesiątki tysięcy**.
- Przed dużymi testami warto to zmierzyć: `evtest capacity --sizes 1000,5000,10000,20000` na mocku
  pokaże, gdzie kończą się możliwości samej maszyny z `evtest`.

## Dlaczego miliona nie da się uruchomić z jednej maszyny?

- **Porty:** z jednego adresu IP do jednego adresu i portu CPMS można otworzyć maksymalnie ok.
  64 tys. połączeń TCP – to ograniczenie sieci, nie `evtest`.
- **Pamięć:** każda ładowarka to połączenie i kilka lekkich wątków; milion to dziesiątki GB RAM –
  rozsądnie dopiero na wielu maszynach.
- **Limity systemu:** liczba otwartych plików (`ulimit -n`) i zakres portów efemerycznych trzeba
  podnieść już przy kilkudziesięciu tysiącach.

Rozwiązanie to **tryb rozproszony**: np. 20–50 podów w Kubernetesie po 20–50 tys. ładowarek, każdy
z własnym IP (to eliminuje limit portów), sterowanych przez koordynatora, który rozdziela ładowarki,
synchronizuje scenariusz (np. „w 10. sekundzie odetnij 30% floty” – jednocześnie na wszystkich
maszynach) i łączy wyniki w jeden raport. **Tego trybu jeszcze nie ma** – to etap
*V3 – Fleet Scale* w [roadmapie](roadmap.md).

## Czy da się już teraz rozłożyć flotę na kilka maszyn?

Tak, ręcznie: uruchom `evtest` na kilku maszynach jednocześnie, każdą instancję z innym prefiksem
ID i swoją częścią floty, np.:

```text
# maszyna A                      # maszyna B
fleet:                           fleet:
  chargers: 30000                  chargers: 30000
  id_prefix: "A-"                  id_prefix: "B-"
  ramp_up: 5m                      ramp_up: 5m
```

Obciążenie CPMS będzie prawdziwe. Ograniczenia: wyniki trzeba składać ręcznie z kilku raportów,
a scenariusze nie są zsynchronizowane co do sekundy między maszynami.

## Na co uważać przy teście bardzo dużej floty?

1. **Środowisko CPMS musi mieć rozmiar produkcyjny.** Milion stałych połączeń WebSocket to zadanie
   dla load balancerów i wielu instancji bramki OCPP – test na małym stagingu pokaże tylko, że
   staging jest mały.
2. **Sam ruch „w spoczynku” jest duży.** Przy heartbeacie co 60 s milion ładowarek to ok. 17 tys.
   wiadomości na sekundę, zanim ktokolwiek zacznie ładować; do tego pomiary z sesji.
3. **Najgroźniejszy jest reconnect storm, nie stały ruch.** Po restarcie CPMS albo awarii load
   balancera wszystkie ładowarki łączą się ponownie naraz – ten scenariusz (`reconnect_storm`,
   `boot_storm`) trzeba sprawdzić koniecznie.
4. **Zwiększaj skalę stopniowo.** `evtest capacity --sizes 1000,10000,50000,100000,…` szuka punktu
   załamania krok po kroku. Jeśli CPMS pada przy 50 tys., milion nie ma sensu, dopóki tego nie
   naprawicie.
5. **Patrz też na metryki CPMS od środka.** `evtest` mierzy z perspektywy ładowarek (czasy
   odpowiedzi, błędy, reconnecty); przyczynę – CPU, baza danych, kolejki – pokażą metryki samego
   CPMS (np. w Grafanie). Łączenie ich w jednym raporcie jest na roadmapie.
6. **Ustal realny cel.** Czy flota rzeczywiście dojdzie do miliona? Zwykle testuje się 2–3×
   przewidywany szczyt – może wystarczy np. 200 tys.
7. **Uzgodnij test z zespołem CPMS** – test na taką skalę obciąża wspólną infrastrukturę.

## Jak dojść do testu na milion ładowarek krok po kroku?

1. **Zmierz** maksymalną liczbę ładowarek na jedną instancję `evtest` i zużycie pamięci na
   ładowarkę.
2. **Odchudź wirtualną ładowarkę**, jeśli pomiar tego wymaga.
3. **Zbuduj tryb rozproszony** (koordynator + workery w K8s) ze wspólnym raportem.
4. **Uruchom `capacity`** na środowisku CPMS o rozmiarze produkcyjnym, zaczynając od małych liczb.

Kroki 1–3 to praca po stronie `evtest` (jeszcze niezrobiona); do tego czasu da się pracować
obejściem z kilkoma ręcznie uruchomionymi instancjami.

## Jakie wersje OCPP obsługuje evtest?

**OCPP 1.6J i OCPP 2.0.1.** Wirtualna ładowarka ma jeden model zachowania (sesje, awarie, kolejka
offline, limity mocy), a adapter protokołu tłumaczy go na wiadomości wybranej wersji. Wersja jest
ustalana przy każdym połączeniu w negocjacji subprotokołu WebSocket – tak jak u prawdziwych
ładowarek. Szczegóły i tabela różnic: [protocols.md](protocols.md).

## Jak wybrać protokół dla testu?

Są trzy poziomy ustawień – od najbardziej ogólnego do najbardziej szczegółowego:

| Gdzie | Działa na | Przykład |
|---|---|---|
| `target.protocol` | całą flotę (domyślnie `ocpp1.6`) | `protocol: ocpp2.0.1` |
| `fleet.defaults.protocol` | wszystkie modele floty | `protocol: auto` |
| `fleet.models[].protocol` | ładowarki danego modelu | `protocol: ocpp1.6` |

Wygrywa ustawienie najbardziej szczegółowe: model > `fleet.defaults` > `target`.
Możliwe wartości: `ocpp1.6`, `ocpp2.0.1`, `auto`.

Jak wybrać wariant:

| Chcesz… | Użyj |
|---|---|
| sprawdzić zgodność CPMS z konkretną wersją (np. przed włączeniem 2.0.1) | **jednej wersji** – `target.protocol` |
| odwzorować prawdziwą flotę, w której stare ładowarki mówią 1.6, a nowe 2.0.1 | **floty mieszanej** – `protocol` per model |
| sprawdzić negocjację albo przetestować CPMS, o którym nie wiesz, co obsługuje | **`auto`** |

## Jak przetestować jedną wersję OCPP?

Ustaw wersję w `target`:

```yaml
target:
  url: wss://cpms.staging.example.com/ocpp
  protocol: ocpp2.0.1
suites: [conformance-ocpp201]
```

Bez `protocol` test działa na OCPP 1.6J – istniejące definicje nie wymagają zmian. Żeby porównać
obie wersje, uruchom ten sam plik dwa razy z różnym `--protocol` (niżej).

## Jak zdefiniować flotę mieszaną (1.6 + 2.0.1)?

Dodaj `protocol` przy modelach – udział w flocie wyznacza `weight`:

```yaml
target:
  url: wss://cpms.staging.example.com/ocpp
  protocol: ocpp1.6              # dla modeli bez własnego protocol
fleet:
  chargers: 1000
  models:
    - { profile: generic-ac-22,  weight: 60, protocol: ocpp1.6 }    # starsze AC
    - { profile: generic-dc-150, weight: 30, protocol: ocpp2.0.1 }  # nowe HPC
    - { profile: generic-ac-11,  weight: 10, protocol: auto }       # wybiera CPMS
```

Taki test sprawdza, czy CPMS obsługuje obie wersje jednocześnie (wspólna baza, kolejki, API,
wydajność). Akcję scenariusza można zawęzić do jednej wersji selektorem `protocol`, np. awaria
tylko na ładowarkach 2.0.1:

```yaml
- at: 10s
  action: fault
  fault: overtemperature
  protocol: ocpp2.0.1
  percentage: 20%
```

Gotowe demo floty mieszanej: `npm run demo:mixed` (AC na 1.6, DC na 2.0.1).

## Jak działa `auto` i kiedy go używać?

Ładowarka z `auto` oferuje w handshake WebSocket obie wersje (`ocpp2.0.1, ocpp1.6`), a **CPMS
wybiera jedną** – zgodnie ze swoją listą preferencji. To „system sam dobierze”: działa z CPMS, który
obsługuje tylko 1.6, tylko 2.0.1 albo obie.

Używaj, gdy:

- nie wiesz, co obsługuje CPMS – pierwszy test z `auto` to pokaże (raport, niżej),
- chcesz sprawdzić, że CPMS wybiera wersję, której oczekujesz (np. 2.0.1 dla nowych stacji),
- odwzorowujesz ładowarki, które same negocjują wersję.

Nie używaj `auto` do testu zgodności konkretnej wersji – wtedy ustaw ją wprost, żeby wynik nie
zależał od konfiguracji CPMS. Gdy CPMS nie wybierze żadnej z oferowanych wersji, ładowarka
zapisze zdarzenie `subprotocol_mismatch`.

Mock CPMS domyślnie preferuje 2.0.1; `evtest mock-cpms --protocols ocpp1.6` udaje CPMS tylko 1.6,
a `--protocols ocpp1.6,ocpp2.0.1` – CPMS preferujący 1.6.

## Jak zmienić protokół bez edycji pliku YAML?

- flagą: `evtest run -f test.yaml --protocol ocpp2.0.1` (nadpisuje `target.protocol`; modele z
  własnym `protocol` go zachowują),
- zmienną w YAML: `protocol: ${CPMS_PROTOCOL:-ocpp1.6}` i np. `CPMS_PROTOCOL=auto npm run smoke`
  (`examples/smoke.yaml` już to ma; `run.sh` przekazuje `CPMS_*` także do Dockera),
- demo: `npm run demo:201`, `npm run demo:mixed`, `./run.sh demo --protocol auto`.

W CI wygodnie uruchomić ten sam test w macierzy jobów: `--protocol ocpp1.6` i `--protocol ocpp2.0.1`.

## Skąd wiem, jakim protokołem faktycznie rozmawiała flota?

- konsola: wiersz `OCPP protocol`, np. `ocpp1.6 × 21, ocpp2.0.1 × 9`,
- `result.json`: `protocol` (wersje) i `protocols` (liczba ładowarek na wersję); `models` zawiera
  skonfigurowany protokół modelu,
- oś czasu ładowarki: zdarzenia `connected` i `boot_accepted` mają wersję w szczegółach,
- mock CPMS: `GET /api/chargers` pokazuje protokół każdej ładowarki.

## Czy scenariusze trzeba pisać osobno dla 1.6 i 2.0.1?

Nie. Scenariusze sprawdzają zdarzenia ładowarki (`tx_started`, `status:Charging`, `reconnected`…),
które są takie same w obu wersjach. Komendy z CPMS mają zdarzenia niezależne od wersji –
`command:remote_start`, `command:remote_stop`, `command:reset`, `command:unlock` itd. – obok
nazwy wiadomości na drucie (`received:RemoteStartTransaction` w 1.6,
`received:RequestStartTransaction` w 2.0.1). We własnych scenariuszach używaj `command:*`.
Zestawy `conformance-ocpp16` i `conformance-ocpp201` zawierają te same scenariusze.

## Co zmienić w komendach CPMS i progach przy 2.0.1?

- **ID transakcji to tekst (UUID)**, nie liczba – w JSON weź `{{.TransactionID}}` w cudzysłów:
  `body: '{"transactionId":"{{.TransactionID}}"}'`.
- **API CPMS może być inne dla 2.0.1** (np. `RequestStartTransaction` z `evseId`). Jeśli twój CPMS
  ma osobne endpointy, przygotuj osobne pliki testu albo użyj `${…}` w URL-ach komend.
- **Progi per akcja**: w 2.0.1 start, pomiary i koniec transakcji to `TransactionEvent`, więc próg
  na `StartTransaction` nie obejmie ładowarek 2.0.1 – dodaj
  `actions: { TransactionEvent: { max_latency_p95: 300ms } }`. Progi bez danych są pomijane, więc
  można trzymać oba naraz.

## Gdzie w tym wszystkim jest roaming (OCPI)?

Roaming nie jest wartością `protocol` – OCPI łączy CPMS z partnerami (eMSP, huby), a nie
ładowarkę z CPMS. Planowany jest jako osobna sekcja testu (np. `roaming:` z wirtualnym partnerem),
która będzie korzystać z tej samej floty: „kierowca z kartą partnera ładuje na ładowarce 2.0.1,
CPMS wysyła sesję i CDR do partnera”. Patrz [roadmap.md](roadmap.md).

## Jak przetestować CPMS, który wymaga TLS, haseł albo certyfikatów?

Ustaw profil bezpieczeństwa w `target.security` – działa dla OCPP 1.6 i 2.0.1:

```yaml
target:
  url: wss://cpms.staging.example.com/ocpp
  security:
    profile: 2                                   # 1 Basic auth, 2 TLS + Basic auth, 3 TLS + certyfikat klienta
    password: "{{.ChargerID}}-${CPMS_CP_SECRET}" # hasło per ładowarka
    ca_file: certs/staging-ca.pem                # gdy CPMS ma certyfikat z prywatnego CA
```

Dla profilu 3 `evtest` sam wystawi każdej ładowarce certyfikat (CN = ID ładowarki) z testowego CA,
któremu ufa CPMS: `client_ca: { cert: certs/ca.pem, key: certs/ca-key.pem }`. Testowe CA i certyfikat
serwera wygenerujesz przez `evtest certs`. Scenariusze `basic_auth_rejected` i `password_rotation`
sprawdzają odrzucanie złych haseł i zmianę hasła przez CPMS. Całość: [security.md](security.md);
spróbuj `npm run demo:secure`.

## Jak przetestować aktualizacje firmware?

Dodaj komendę, która w CPMS uruchamia aktualizację, i zestaw `firmware`:

```yaml
target:
  commands:
    update_firmware:
      url: https://cpms/api/chargers/{{.ChargerID}}/firmware
      body: '{"location":"https://fw.cpms/ac22-2.2.0.bin"}'
suites: [firmware]
```

Ładowarki naprawdę pobierają plik (przez swoje łącze, więc awarie sieci działają też na pobieranie),
czekają z instalacją na koniec sesji, restartują się i zgłaszają nową wersję. Akcja `firmware_fault`
psuje część rolloutu (nieudane pobranie, zły podpis, nieudana instalacja, ładowarka, która nie wraca).
Szczegóły: [firmware.md](firmware.md).
