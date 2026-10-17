# Roadmapa

| Wersja | Zakres | Status |
|---|---|---|
| **V1 – OCPP Testing** | wirtualna flota OCPP 1.6J, biblioteka scenariuszy, YAML jako kod, progi, PASS/FAIL, JUnit/HTML/JSON, integracja z CI, mock CPMS | ✅ w repo |
| **V2 – Chaos Engineering** | awarie sieci ✅, awarie sprzętu ✅, chaos CPMS przez `exec` ✅; dalej: natywne akcje Kubernetes (kill pod, network policy), awarie DB/kolejki, losowe eksperymenty („Run Chaos Experiment”: N losowych scenariuszy z biblioteki) | częściowo |
| **V3 – Fleet Scale** | `capacity` ✅; dalej: tryb rozproszony (koordynator + workery w K8s), 50k–100k ładowarek, zbieranie metryk CPMS (CPU, RAM, połączenia DB, lag Kafki) z Prometheusa do raportu | częściowo |
| **V4 – Production Replay** | `--trace` zapisuje ruch OCPP w JSONL ✅; dalej: import logów CPMS, sanityzacja (RFID, ID), konwersja na scenariusz, odtwarzanie z zachowaniem czasu i skalowaniem | początek |
| **V5 – Firmware Validation** | `matrix` (CPMS × model/firmware) ✅; dalej: profile zachowań konkretnych firmware (quirki, kolejność wiadomości), OCPP 2.0.1 / 2.1, wynik ⚠️ dla częściowej zgodności | częściowo |
| **V6 – Digital Twin** | import listy prawdziwych ładowarek (modele, firmware, lokalizacje, parametry sieci, statystyki sesji) → flota wirtualna o tym samym rozkładzie | planowane |
| **V7 – AI** | analiza przyczyn awarii (ruch OCPP + logi + trace + metryki + poprzednie wydania), automatyczne generowanie testów regresji z wzorców produkcyjnych | planowane |

Walidacja na prawdziwym CPMS: SteVe 3.14.1 (`npm run steve`, `deploy/steve/`) ✅.

## Najbliższe kroki techniczne

1. OCPP 2.0.1 (TransactionEvent, NotifyReport, Device Model) za tym samym interfejsem ładowarki.
2. Tryb rozproszony floty (gRPC/HTTP koordynator, shardowanie po ID ładowarki).
3. OpenTelemetry: span per wywołanie OCPP z correlation ID, eksport do Tempo/Jaeger.
4. GitHub Action / GitLab template opakowujące `evtest run` + komentarz z wynikiem w PR.
5. Web Console: historia przebiegów, trend regresji między wydaniami, drill-down do osi czasu – szczegółowy plan w [roadmap-ui.md](roadmap-ui.md).
