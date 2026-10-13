# Kontekst: Brama potoku CI (Pipeline Gate) — supporting

Model wewnętrzny kontekstu, z `docs/CONCEPT.md` §10 i §16 („CI integration + PASS/FAIL + raport”), dla
solution-architect i wykonawcy. Granice i relacje: [../context-map.md](../context-map.md). Pojęcia:
[../glossary.md](../glossary.md).

**Zdanie-odpowiedzialność:** zamienić wyzwalacz z potoku CI na żądanie przebiegu, a werdykt — na jednoznaczną
decyzję potoku. Dostarczyć ją **raz**, idempotentnie, w stabilnym formacie.

**Dlaczego supporting, a nie generic:** transport jest cudzy i gotowy (webhook, kod wyjścia, check run), więc adaptery
są generic. Ale dwie rzeczy są nasze i mają wartość: tłumaczenie payloadu producenta CI na `ReleaseUnderTest`
(czyli odpowiedź „co właściwie testujemy”) oraz **język publiczny werdyktu**, od którego zaczną zależeć klienci.

## 1. Agregat `PublishedVerdict`

**Korzeń:** `TestRunId` (jeden werdykt na przebieg). **Granica:** jeden werdykt i stan jego dostarczenia do
wszystkich celów.

| Element | Rodzaj | Zawartość |
|---|---|---|
| `GateDecision` | VO | `ALLOW` (exit 0) · `BLOCK` (exit 1) · `NEUTRAL` (exit zarezerwowany dla `ERRORED` — → O-1) |
| `VerdictPayload` | VO | język publiczny `TestVerdict v1`: werdykt, `ReleaseUnderTest`, podsumowanie, lista naruszeń, odnośnik do raportu |
| `PublicationTarget` | encja (1..n) | rodzaj (`webhook` · `github_check_run` · `gitlab_report` · `exit_code`), adres, odnośnik do sekretu |
| `DeliveryAttempt` | encja (0..n) | numer próby, moment, wynik, kod odpowiedzi |
| `DeliveryState` | VO (maszyna stanów) | `Pending → Delivering → Delivered` oraz `Failed(retryable)` i `GivenUp` |
| `IdempotencyKey` | VO | klucz dostarczenia per `(TestRunId, target)` |

**Niezmienniki:**
1. Jeden przebieg = **co najwyżej jeden** werdykt opublikowany na dany cel; powtórne dostarczenie z tym samym
   `IdempotencyKey` nie tworzy nowego faktu.
2. `VerdictPayload` jest niezmienny po utworzeniu — potok mógł już na nim oprzeć decyzję.
3. `GateDecision` wynika z werdyktu jednoznacznie, bez interpretacji (tabela w sekcji 3).
4. Sekret (token webhooka, poświadczenie do CI) nigdy nie jest częścią agregatu ani zdarzenia — tylko **odnośnik**
   do zmiennej środowiskowej lub magazynu sekretów.
5. Każda nieudana próba zostaje zapisana; `GivenUp` po wyczerpaniu ponowień jest **faktem do zgłoszenia człowiekowi**,
   nie cichą porażką (zawieszony potok klienta to incydent).

## 2. Agregat `TestRunRequest` (wyzwalacz)

**Korzeń:** `RequestId`. Powstaje z payloadu potoku i jest tłumaczony przez ACL na komendę `RequestTestRun`.

| Element | Rodzaj | Zawartość |
|---|---|---|
| `TriggerSource` | VO | `github_actions` · `gitlab_ci` · `jenkins` · `manual` · `api` |
| `ReleaseUnderTest` | VO | wersja CPMS, commit SHA, adres środowiska efemerycznego, identyfikator uruchomienia potoku |
| `TestPlanRef` | VO | ścieżka do dokumentu test-jako-kod w repozytorium + commit |
| `RequestIdempotencyKey` | VO | zwykle `(repo, commit, workflowRunId, attempt)` |

**Niezmienniki:** żądanie bez `ReleaseUnderTest` i bez `TestPlanRef` jest odrzucane na krawędzi (nie wpuszczamy
niepełnych danych do środka) · powtórzony `RequestIdempotencyKey` wskazuje **ten sam** przebieg, nie tworzy nowego
(potoki CI dublują webhooki i ponawiają zadania).

## 3. Odwzorowanie werdyktu na decyzję potoku

| `Verdict` | `GateDecision` | Kod wyjścia | Znaczenie dla klienta |
|---|---|---|---|
| `PASSED` | `ALLOW` | 0 | wydanie spełnia oczekiwania i progi |
| `FAILED` | `BLOCK` | 1 | wydanie nie spełnia oczekiwań — nie wdrażaj |
| `ERRORED` | `NEUTRAL` | 2 rozstrzygnięte 2026-10-12 | **nasza** platforma nie wykonała testu; to nie ocena wydania |
| `ABORTED` | `NEUTRAL` | 2 rozstrzygnięte 2026-10-12 | przebieg przerwany decyzją człowieka; **przekroczenie maksymalnego czasu przebiegu daje `ERRORED`**, nie `ABORTED` (O-7, 2026-10-13) |

Reguła jest gotowa: `ERRORED` odwzorowuje się na `GateDecision.NEUTRAL` — kod wyjścia zarezerwowany, niezależny od
`ALLOW`/`BLOCK`. `ERRORED` nie blokuje wydania, bo awaria naszej platformy nie jest oceną CPMS pod testem; zgłaszamy
fakt „nie wiemy”, a nie werdykt o wydaniu.

## 4. Zdarzenia i polityki

| Zdarzenie | Kiedy |
|---|---|
| `TestRunRequestAccepted` / `TestRunRequestRejected(reason)` | po tłumaczeniu payloadu z CI |
| `VerdictPublished(target)` | skuteczne dostarczenie |
| `VerdictDeliveryFailed(target, attempt)` | nieudana próba (ponawialna) |
| `VerdictDeliveryGivenUp(target)` | wyczerpane ponowienia — wymaga uwagi człowieka |
| `ReleaseBlocked` | `GateDecision = BLOCK` — zdarzenie biznesowe („to wydanie zostało zatrzymane”) |

| Polityka | Reguła |
|---|---|
| Idempotencja wejścia | Ten sam `RequestIdempotencyKey` → ten sam `TestRunId` |
| Idempotencja wyjścia | Dostarczenie „co najmniej raz” plus `IdempotencyKey`, więc odbiorca nigdy nie zobaczy dwóch różnych werdyktów dla jednego przebiegu |
| Ponowienia | Wykładnicze wycofanie dla błędów ponawialnych (5xx, timeout); brak ponowień dla 4xx (zła konfiguracja celu — zgłoś użytkownikowi) |
| Sekrety | Wyłącznie ze zmiennych środowiskowych lub magazynu sekretów; nigdy w payloadzie, zdarzeniu ani logu |
| Dane z zewnątrz są danymi | Payload z potoku CI jest **danymi do walidacji**, nigdy treścią do wykonania |
| Wersjonowanie języka | `TestVerdict v1` jest kontraktem publicznym; zmiana niezgodna wstecz = `v2` obok, nie modyfikacja `v1` |

## 5. Wzorce integracji

- **ACL** po naszej stronie dla każdego producenta CI — kształtu payloadu GitHuba czy GitLaba nie negocjujemy, ale
  nie wpuszczamy go do środka. Jedyne wyjście ACL-a to `ReleaseUnderTest` i `TestPlanRef`.
- **Published Language `TestVerdict v1`** na wyjściu — konsumenci (webhooki klienta, dashboardy) dostosowują się
  do naszego formatu. Dlatego jest wersjonowany i udokumentowany, a nie „tym, co akurat zwraca serwis”.
- **Conformist** wobec mechaniki poszczególnych producentów (format check run, pola raportu w GitLabie) — tylko
  w adapterze.

## 6. Otwarte pytania (lokalne)
- [ ] Którzy producenci CI wchodzą do MVP? §15 wymienia GitHub Actions, GitLab CI, Jenkins i ArgoCD — cztery
      adaptery to realny koszt. Przyjęłam `[założenie]`: MVP = GitHub Actions + ogólny webhook. → właściciel produktu
- [ ] Czy brama działa synchronicznie (potok czeka na koniec przebiegu, §11: ~18 minut), czy asynchronicznie
      (webhook + status commita)? Wpływa na kontrakt i na limity czasu po stronie klienta. → właściciel produktu / architekt
- [ ] Czy klient dostaje raport jako artefakt w potoku (plik), czy tylko odnośnik do naszej konsoli?
      → właściciel produktu
- [ ] Kto zestawia środowisko efemeryczne CPMS (§10): potok klienta czy nasza platforma? Przyjęłam `[założenie]`:
      potok klienta, a my dostajemy gotowy adres w `ReleaseUnderTest`. To istotne dla zakresu MVP. → właściciel produktu
- [ ] Czy werdykt ma być podpisywany (możliwość udowodnienia, że dany release przeszedł testy)? → właściciel produktu

## 7. Przekazanie
- **Dla:** solution-architect, potem wykonawca tego kontekstu.
- **Przeczytaj:** sekcję 3 (odwzorowanie werdyktu) i 4 (polityki idempotencji).
- **Zrób:** zaprojektuj dostarczanie werdyktu jako outbox z ponowieniami i zdefiniuj schemat `TestVerdict v1`
  jako artefakt wersjonowany razem z dokumentacją publiczną.
- **NIE rób:** nie licz tu werdyktu ani progów (to Wykonanie testu); nie trzymaj sekretów w repozytorium ani
  w payloadzie; nie dodawaj kolejnych adapterów CI przed rozstrzygnięciem pierwszego otwartego pytania.
