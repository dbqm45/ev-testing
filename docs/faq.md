# FAQ

- [Co testuje evtest?](#co-testuje-evtest)
- [Czego evtest nie testuje?](#czego-evtest-nie-testuje)
- [Jak sprawdzić, jak CPMS zachowa się przy milionie ładowarek?](#jak-sprawdzić-jak-cpms-zachowa-się-przy-milionie-ładowarek)
- [Ile ładowarek obsłuży jedna instancja evtest?](#ile-ładowarek-obsłuży-jedna-instancja-evtest)
- [Dlaczego miliona nie da się uruchomić z jednej maszyny?](#dlaczego-miliona-nie-da-się-uruchomić-z-jednej-maszyny)
- [Czy da się już teraz rozłożyć flotę na kilka maszyn?](#czy-da-się-już-teraz-rozłożyć-flotę-na-kilka-maszyn)
- [Na co uważać przy teście bardzo dużej floty?](#na-co-uważać-przy-teście-bardzo-dużej-floty)
- [Jak dojść do testu na milion ładowarek krok po kroku?](#jak-dojść-do-testu-na-milion-ładowarek-krok-po-kroku)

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
