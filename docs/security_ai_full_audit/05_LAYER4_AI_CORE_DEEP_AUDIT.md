# Audit Mendalam Lapisan 4 — Python AI Core, Jarvis Voice, RAG, Governance & Autonomous Daemons (28 Subsistem: 7.1–7.28)

> **Status Baseline Pra-Remediasi (`2026-11-23`):** Dokumen ini dipertahankan utuh sebagai potret temuan audit pra-remediasi. Untuk status perbaikan pasca-remediasi (`aa1c5c5..72c6524`) dan bukti verifikasi live runtime (Rule #6), rujuk `01_EXECUTIVE_SUMMARY.md` (§4), `10_SECURITY_RISK_SCORECARD_0_TO_100.md` (§5), `13_EVIDENCE_INDEX_AND_TEST_BASELINE.md` (§4), `14_REMEDIATION_ROADMAP_P0_TO_P4.md`, dan `15_SECURITY_HARDENING_CHECKLIST.md`.

**Tanggal Audit:** 2026-11-23  
**Mode:** Read-Only Evidence-Based Audit (Master Directive L4)  
**Environment Venv Terverifikasi (`SERVER/python_ai_core/venv/bin/python`):**  
- **Terpasang (`True`):** `redis`, `nats`, `psycopg2`, `pydantic`, `openwakeword`, `edge_tts`, `sklearn`.  
- **Tidak Terpasang (`False`):** `faster_whisper`, `kokoro_onnx`, `pvporcupine`, `torch`, `sentence_transformers`, `chromadb`, `fastapi`, `uvicorn`, `pgmpy`, `dowhy`.

---

## Ringkasan Eksekutif Lapisan 4 (28 Subsistem)

Audit kode sumber langsung menemukan kesenjangan signifikan antara nama modul/klaim arsitektur dengan implementasi runtime:
1. **Modul AI/ML Palsu atau Rule-Based (`1.0–1.5 / 5`):** `LocalDecisionTreeEngine` (7.15), `LLMJudgeEvaluator` (7.28), `SOPClaritySynthesizer` (7.6), `AIChaosMonkey`/`AutonomousChaosWorker` (7.21), dan evaluator canary `RegressionTestRunner`/`PromptABTester` (`MockOutputSynthesizer`, 7.27) tidak menjalankan model ML, LLM judge, atau chaos nyata, sementara `BaumWelchDBNTrainer` (7.9) melakukan counting terawasi palsu bukan EM forward-backward.
2. **Komponen Produksi Nyata yang Melemah Karena Bypass Lintas-Kanal & Bug Wiring (`2.0–3.5 / 5`):** `PolicyEngine` (7.19), `ExecutionEngine`/`VerificationEngine` (Rule #6), `RAGEngine` (pgvector + BM25 + RRF), `AutoEscalationEngine` (7.13), `DynamicBayesianNetwork` (7.9), dan `DecisionNetworkEngine` (7.10) memiliki fondasi algoritma & DB yang nyata, namun dilumpuhkan oleh bypass RBAC/REST (`api_router.py:284-337`, Voice, Chat, Telegram, Go endpoints), bug key mismatch (`all_verified` vs `verified`/`passed`), ketiadaan tenant isolation (`site_id`/`tenant_id`), dan singletons yang tidak dipanggil (`AIMemoryGraph`, `ModelEvaluatorPipeline`, `ObsidianHotReloadSyncDaemon` dengan `nc=None`).

---

## Audit Per-Subsistem (`7.1` – `7.28`)

### 7.1 Jarvis Voice & Duplex Server (`SERVER/jarvis/**`)
- **Status:** Partial (`Maturity: 2.0 / 5`).
- **Nyata vs Simulasi/Hilang:** Server RFC6455 HTTP/WS (`SERVER/jarvis/api/jarvis_voice_server.py`), state machine barge-in berbasis `generation_id` (`duplex_session.py`), `OpenWakeWord` (`wake_word_detector.py`), clause-streaming TTS (`edge-tts` / Gemini Live + circuit breaker `tts_provider.py`), dan Gemini ReAct loop (`agentic_dispatcher.py`, max 3 langkah) nyata. **Namun**, `faster_whisper`, `kokoro_onnx`, dan `pvporcupine` tidak ada di venv (STT fallback passthrough `text_caption`; TTS jatuh ke Klatt formant WAV atau scraping `translate.google.com/translate_tts`); `voice_health.py:129-133` selalu melaporkan STT `"available"`; `WorkflowGovernanceControlPlaneV40` (`L471-478`) meng-hardcode `"status": "COMPLETED_VERIFIED"`; `JarvisHITLFeedback._execute_action` (`hitl_feedback.py:310-319`) log & return `True` bila callback `None`; `IntentRouter` memakai regex + 3-gram Jaccard; `SandboxVerifier` memakai regex blacklist, bukan kontainer sandbox.
- **Temuan Keamanan & Reliabilitas:**
  - **[CRITICAL | CWE-287] Broken `_verify_auth()` (`jarvis_voice_server.py:185-195`):** Menerima **sembarang header `Authorization` non-empty** tanpa verifikasi tanda tangan JWT maupun HMAC!
  - **[CRITICAL | CWE-290 / CWE-306] Proxy Auth Bypass & Header Role Spoofing (`middleware.go:275-281,298`; `jarvis_voice_server.py:576-578,867-876`):** Portal memberi role `noc_operator` tanpa auth/CSRF pada `/api/jarvis/voice/*`; Jarvis server mempercayai `X-Operator-User`, `X-Operator-Role`, dan JSON `operator_role` dari client. Zero speaker authentication / anti-replay voice spoofing.
  - **[HIGH | CWE-362 / CWE-770] WS Frame Interleaving Race & Unused Rate Limiter (`jarvis_voice_server.py:617-643`, `voice_health.py:18,83`, `stt_provider.py:268-295`):** Thread daemon memanggil `_send_ws_frame` tanpa socket write lock; `VoiceRateLimiter` tidak pernah dipanggil; `_stream_buffers` dapat bocor saat WS putus mendadak.
  - **[HIGH | CWE-862] Bypass Konfirmasi K-07 (`intent_action_handler.py:259-292`, `agentic_dispatcher.py:803-822`, `workflow_governance_control_plane.py:402-478`):** `ESCALATE`/`DEFER` dan `_tool_assign_engineer` lolos kontrol voice HITL; `SignedVoiceApprovalV40` memakai SHA-256 tanpa HMAC secret dan tidak mengecek `expires_at`; `one_click_remediator.py` mengonfirmasi aksi dengan kata tunggal (`"ya"`, `"setuju"`).

### 7.2 AI Supervisor Cognition (`SERVER/python_ai_core/ai_supervisor.py`, `supervisor/**`)
- **Status:** Implemented with Gaps (`Maturity: 3.0 / 5`).
- **Nyata vs Simulasi:** Orkestrasi NATS JetStream triage/approval, `EngineCircuitBreaker`, DB `recovery_mode`, dan alur multi-LLM debate/consensus/critic nyata. Namun `ai_supervisor.py:118-136` menginstansiasi `world_model`, `knowledge_fabric`, `goal_engine`, `decision_engine`, `evolution_engine`, dan `arch_auditor` sebagai variabel lokal tak terpakai.
- **Temuan Kritis (`supervisor/handlers/incident_triage.py`):**
  - **[HIGH] Injection Shield Fail-Open & Ack Leak (`L149-154`):** Saat `sanitize_input_payload` menandai prompt injection (`not is_clean`), supervisor hanya mencatat warning dan **tetap melanjutkan pemrosesan**; jalur exception return tanpa `msg.ack()`/`msg.nak()`.
  - **[HIGH] Fast-Track Safety Bypass (`L677-745`):** System-1 dan Tier-1 fast-track melewati Multi-Agent Debate, Consensus, Anti-Hallucination, Critic, Counterfactual, dan Security Validation.
  - **[MEDIUM] Neutralized Critic Embedding (`L644,982,999`):** Melempar dummy vector nol `[0.0]*768` ke `AdversarialCriticEngine`.
  - **[MEDIUM] Corrupted `elapsed_ms` (`L1387-1391`) & Rule #6 Counter Violation (`L1481`):** `locals().get('elapsed_ms') or locals().get('start_time')` menilai epoch `start_time` lalu di-clamp ke `150`; blok `finally:` selalu memanggil `telemetry.record_incident_resolved()` meski status masih `AWAITING_APPROVAL`.

### 7.3 Multi-LLM Router (`engines/llm_router.py`, `resilience/circuit_breaker.py`, `core/llm_cost_optimizer.py`)
- **Status:** Partial (`Maturity: 2.5 / 5`).
- **Temuan:** `OPENAI_COMPATIBLE_PROVIDERS` mendeklarasikan 9 provider (`L21-31`), namun routing/circuit-breaker hanya mengimplementasikan 4 (`gemini`, `groq`, `deepseek`, `openrouter`); `KeyPoolManager` + rotasi 429 **hanya aktif untuk `gemini`**, sementara `groq`/`deepseek`/`openrouter` terkunci pada satu key tanpa rotasi maupun thread lock (`L313, 371-401`); `_check_budget` (`L472-488`) mengabaikan budget dinamis `IncidentScorer`, melewatinya ketika `incident_id=""` (default), punya race non-atomic Redis get+incrby, dan fail-open saat Redis down; `ai_learning_curriculum.new_diagnostic_rule` disuntikkan ke `clean_prompt` tanpa sanitasi (`L536-551`); `PromptNormalizer` hanya meredaksi `bearer`/`api_key` (`L165-167`, lolos DSN/SSH key/JWT); `rule_engine_fallback` terdefinisi dua kali (`L425` tertimpa `L626`).

### 7.4 RAG 3.0 & Reranker (`engines/rag_engine.py`, `engines/agentic_rag_engine.py`, `engines/reranker.py`, `services/rag_service.py`)
- **Status:** Partial (`Maturity: 2.5 / 5`) — *Audit Pasca-Hardening RAG*.
- **Verifikasi Gap Utama:**
  1. **Chunking — MISSING:** Tidak ada recursive/semantic text splitter; `rag_engine.py` hanya memotong string datar `[:4000]`.
  2. **ACL / Tenant Isolation — MISSING:** Query pgvector, GIN BM25 SQL, dan key cache Redis `f"{query_text}:os={host_os or 'any'}"` (`rag_engine.py:203-214,576`) tidak menyertakan `tenant_id`, `site_id`, atau filter role/RBAC.
  3. **Prompt Injection Inside Docs — MISSING:** `symptoms`, `root_cause`, dan `resolution` dari `knowledge_vectors` tidak disanitasi/dikarantina sebelum masuk prompt LLM (`agentic_rag_engine.py:593-605`).
  4. **Citations — BROKEN / FABRICATED:** Ketika `rag_engine.py:595-596` mengembalikan sentinel `[{"status": "DEGRADED", "error": "no_matching_vectors"}]`, `agentic_rag_engine.py:266-278,405-417` memakai fallback `or 0.75`, memalsukan **citation `KEDB_VECTOR_DB` berkepercayaan `0.75`** dari payload error dan mem-bypass guard bukti kosong (`:284,422`)! `incident_id` juga tidak dikembalikan di citation.
  5. **Reranker, Cache & Endpoint Mock:** `sentence_transformers` tidak ada di venv (`reranker.py:16-20`, selalu memakai Jaccard heuristic); `cache_manager.py:149` memanggil `redis_client.keys(...)` (blocking!); `routers/api_router.py:339-350` (`POST /api/v1/rag/query`) mengembalikan mock statis `sop-dns-01`; `AgenticRAGEngine._synthesize_actionable_plan` memakai template `if/elif` bukan LLM; belum ada benchmark IR terlabel (Recall@k, MRR, NDCG).
- **Pengukuran Live Read-Only (`osi-postgres`):** BM25 GIN query cold = **`193.08 ms`**; pgvector cosine top-5 pada 2.620 vektor = **`914.91 ms`** (dan mengembalikan status `DEPRECATED` / `ARCHIVED` di top-5 jika query mentah tidak memfilter status!).

### 7.5 AI Sandbox Promotion Engine (`learning/sandbox_promotion_engine.py`, `learning/sandbox_pipeline_orchestrator.py`)
- **Status:** Partial / Static Heuristic (`Maturity: 1.5 / 5`).
- **Temuan:** **Eksekusi sandbox container/VM terisolasi TIDAK ADA** — `run_sandbox_dryrun_verification` hanya menghitung penalti panjang teks/blacklist. Gate Rule #6 pada `sandbox_promotion_engine.py:105,113` bersifat **self-satisfying** (`"Skrip Eksekusi"` ada di `required_sections` sekaligus `"skrip eksekusi"` ada di `rule6_markers`!). Substring `"rm "` memicu false positive pada kata `"form"`/`"alarm"`. `sandbox_pipeline_orchestrator.py:167-207,259` mengisi tes regresi ke-10 dengan literal `True`, lolos 100% jika `staged_vector=None`, dan meng-hardcode `feedback_score=95.0`.

### 7.6 SOP Clarity Synthesizer 5-Section (`learning/sop_clarity_synthesizer.py`)
- **Status:** Broken / Scripted (`Maturity: 1.0 / 5`).
- **Temuan Kritis:** `run_clarity_synthesizer()` didefinisikan **dua kali** — stub di `L371-395` menimpa implementasi Excel ingestion di `L208-297` dan membocorkan cursor/koneksi. `sync_knowledge_to_playbooks` (`L353-355`) memasukkan SOP ke `playbooks` dengan hardcoded `status='ACTIVE', risk_level='LOW', hitl_approved=TRUE, classification='GOLDEN'` **tanpa review HITL** bahkan untuk skrip `Stop-Service`/`del`/`systemctl`. `synthesize_structured_sop` adalah 5 template `if/elif` statis (`latency < 100ms, status = ONLINE, error_rate = 0%`), dan `generate_dense_vector` memakai Python `hash()` yang diacak `PYTHONHASHSEED` antar proses.

### 7.7 Precision Remediation Analyzer 4-Factor (`cognition/precision_analyzer.py`)
- **Status:** Partial / Scripted (`Maturity: 1.5 / 5`).
- **Temuan:** Rumus 4-faktor `(0.35*rca + 0.30*telemetry_fp + 0.20*os_match + 0.15*hist)` hanya melakukan query pada `source_doc = 'DOCUMENTATION/DITERAPKAN/2026.xlsx'` **tanpa filter `status`** (dapat merekomendasikan baris `REJECTED_SANDBOX`/`DRAFT`), memakai konstanta `0.85`/`0.60` (`L46`) dan tag `"HARDWARE"` (`L47`), serta jika DB gagal mengembalikan fallback hardcoded `Stop-Service -Name 'OSIAgent'` dengan skor `precision_score: 88.5` tanpa `conn.rollback()`.

### 7.8 Causal DAG Root Cause Engine (`cognition/causal_*.py`, `engines/causal_dag_engine.py`, `causal_engine/*`, `phase3/causal/*`)
- **Status:** Partial (`Maturity: 2.5 / 5`).
- **Nyata vs Hardcoded:** `engines/causal_dag_engine.py` melakukan persistensi graf ke PostgreSQL (`reasoning_nodes`, `reasoning_edges`), membaca `device_dependencies` dengan fallback ko-okurensi 3 menit, serta mengkalibrasi bobot `+0.15 / -0.20` (`ingest_causal_feedback`). `cognition/causal_engine.py` mengimplementasikan DFS pemutus siklus dan BFS Noisy-OR (meski docstring mengklaim memilih bobot terkecil padahal menghapus back-edge pertama). Sebaliknya, `CausalGraphEngine` (`cognition/causal_inference.py`) adalah **placeholder statis 7-node** (confidence fixed `95.0`, state node tidak pernah di-reset); `causal_engine/*` (`scm.py`, `do_operator.py`, `counterfactual.py`, `causal_graph.py`) **tidak menerapkan persamaan struktural/do-calculus Pearl nyata** (`CausalValidator` meng-hardcode `policy_ok = True`; `NegativeEvidenceEngine` hanya mengecek 2 variabel); `TopologyEvidenceEngine` (`phase3`) menggunakan dict statis 2 aset.
- **Risiko:** Prompt injection via raw `telemetry_data` ke LLM (`causal_engine.py:319`), query tanpa `site_id` (`causal_dag_engine.py:118-126`), Redis listener thread leak tanpa pembersihan, `CausalMemory` memakai `/tmp/causal_memory.db`.

### 7.9 Dynamic Bayesian Network DBN (`probabilistic/*`)
- **Status:** Implemented Core Math with Critical Trainer/Validation Flaws (`Maturity: 3.0 / 5`).
- **Nyata vs Palsu:** `DynamicBayesianNetwork` (`dynamic_bayesian_network.py`), `ProbabilityCalibrator` (Platt scaling), `BayesianHypothesisEngine` (Bayes + Shannon entropy), `PredictiveTTFEngine` (OLS linear regression), dan `ConfidenceCalibrationEvaluator` (Brier score + ECE) menjalankan matematika nyata. **Namun**:
  - `BaumWelchDBNTrainer` (`baum_welch_em_trainer.py:47-96`) **bukan EM** (tanpa forward-backward $\xi/\gamma$; loop selalu keluar pada iterasi 2 dengan `max_delta = 0.0`).
  - `ReplayValidationPipeline` (`replay_validation_pipeline.py:51`) memodifikasi `dbn.default_transition_matrix`, padahal `update_belief_step` default `role="POS_CASHIER"` yang membaca `role_transition_matrices["POS_CASHIER"]` — sehingga model kandidat dan current tidak pernah dibedakan!
  - `compute_multivariate_observation_likelihood` mengabaikan variabel `z_cpu`, `thread_count`, `open_handles`; `_device_beliefs` unbounded in-memory; `load_model`/`save_model` tanpa validasi path/skema; `BusinessContextEngine` memakai 4 multiplier statis.

### 7.10 Decision Network MEU (`probabilistic/decision_network.py`, `planning/ai_planner.py`, `planning/decision_engine.py`, `active_probing/*`)
- **Status:** Partial (`Maturity: 2.5 / 5`).
- **Temuan:** `DecisionNetworkEngine` memakai rumus utilitas linear (`P(success)*U_s + (1-P)*U_f - downtime_cost - risk_penalty`), tetapi **tidak memarginalisasi atas `belief_distribution`** (hanya pengali `0.7` bila `CRITICAL_FAILURE > 0.5`). `AIPlanningEngine` memasukkan 3 rencana statis berparameter hardcoded dan **tidak mengirim `belief_distribution`** (`L115`), sementara `ClosedLoopDecisionOrchestrator` (`L51`) menginstansiasi `DecisionNetworkEngine` tetapi **tidak pernah memanggilnya**. `DecisionEngine` adalah gate fail-closed yang solid untuk validasi kebijakan/command.

### 7.11 Closed-Loop Decision Orchestrator (`probabilistic/closed_loop_orchestrator.py`, `SERVER/orchestrator/closed_loop/*`, `execution/*`, `routers/api_router.py`)
- **Status:** Partial / Disconnected (`Maturity: 2.0 / 5`).
- **Temuan Kritis:**
  - **[CRITICAL | CWE-840 / Rule #6] HTTP 200 Fake Success (`routers/api_router.py:284-337`):** `_handle_execute_remediation` memanggil `VerificationEngine` dengan `execution_result={"success": True, "exit_code": 0}` hardcoded lalu memeriksa key salah (`verified`/`passed`, bukan `all_verified`) — sehingga meski verifikasi Rule #6 **GAGAL**, API tetap mengembalikan **HTTP 200 dengan `"result": "SUCCESS"` dan `"health_verified": True`**!
  - **Eksekusi Agen Terputus:** `closed_loop_orchestrator.py:148-165` dan `execution/execution_engine.py:79-81` tidak pernah menjalankan/mengirim `script_content` ke agen; `closed_loop_review.py`, `ai_noc_scorecard.py`, dan `recommendation_diff_engine.py` adalah demo statis (`confidence=0.94`, `pct=91`).
  - **[HIGH] State Machine Bypass & Oscillation (`adaptive_incident_model.py:92-105`, `observer_daemon.py:93-107`):** `transition_to()` hanya melog warning pada transisi ilegal dan **tetap mengubah `self.current_state` dan return `True`**! `ActiveObserverDaemon` menciptakan `INC-AUTO-{uuid}` baru tiap siklus tanpa dedup/lock/cooldown.

### 7.12 Cold Data FTS Archive Engine (`knowledge/archive_search_engine.py`, `SERVER/knowledge/interfaces.py`)
- **Status:** Broken Cold-Tier (`Maturity: 2.0 / 5`).
- **Temuan:** `ColdDataArchiveEngine` (`L44,64-115`) **tetap men-query tabel panas `incidents`**, **tidak pernah menerapkan `WHERE created_at < NOW() - min_age_days`**, mengurutkan `created_at DESC` (mengembalikan insiden terbaru bukan arsip dingin!), menghapus tanda baca pada IP/UUID (`192.168.1.1 -> 19216811`), dan mengembalikan insiden fiktif `INC-2024-8849` saat koneksi DB gagal.

### 7.13 3-Level Human Escalation Chain (`engines/escalation_engine.py`, `governance/human_escalation_engine.py`, `escalation/*`)
- **Status:** Operational DB/NATS with Bugs (`Maturity: 3.5 / 5`).
- **Nyata:** `AutoEscalationEngine` (`escalation_engine.py`), `HandoffPackager`, dan `RollbackSnapshotEngine` bekerja langsung ke PostgreSQL dan NATS.
- **Temuan:** `HumanEscalationChain` (`governance/human_escalation_engine.py:111-120`) menyetel flag **`force_executed = True` (`"FORCE_EXECUTE_PLAN_A_EMERGENCY"`)** pada timeout >= 30 menit (melanggar HITL bila dipicu pemanggil). `AutoEscalationEngine` (`L125-166`) memakai `if` terpisah sehingga insiden baru berumur `>= 60m` langsung memicu eskalasi L1, L2, dan L3 sekaligus dalam 1 siklus; `L158-159` membandingkan datetime naive dengan kolom DB berpotensi `TIMESTAMPTZ` (`TypeError`); Telegram payload rentan Markdown injection (`L150`); subject `agent.execute.{device_id}` tidak memvalidasi wildcard NATS (`.`/`*`/`>`).

### 7.14 Anti-Surge Backpressure Control (`cognition/backpressure_controller.py`, `core/backpressure_circuit_breaker.py`, `cognition/active_cognitive_engine.py`)
- **Status:** Operational with Bug (`Maturity: 3.0 / 5`).
- **Temuan:** `TokenBucket` per prefix + circuit breaker nyata, tetapi `ActiveCognitiveEngine` (`L132-145`) memanggil `await msg.nak()` lalu `return` ketika ditolak — yang mengeksekusi blok **`finally: await msg.ack()`** (`L142`) pada setiap pesan ter-throttle! Tidak ada modul yang mengisi `update_queue_depth()` (adaptive throttling dead code); `throttle_ratio` membeku; token bucket tidak memakai lock async; `BackpressureCircuitBreaker` tidak dipakai di mana pun.

### 7.15 Offline Random Forest Fallback (`learning/local_decision_tree_engine.py`)
- **Status:** Fake ML / Static If-Else (`Maturity: 1.0 / 5`).
- **Temuan:** Tidak memakai `sklearn.ensemble.RandomForestClassifier` (meski `scikit-learn` ada di venv); `.pkl` diubah diam-diam menjadi `.json`; `predict_offline_intent` hanya berisi 5 `if` statis (`spooler_err`, `ram>=88`, `cpu>=90`, `disk>=90`, `net_loss>=40`); `LLMRouter.rule_engine_fallback` (`L634`) selalu mengumpankan metrics `{}` kosong sehingga 4 cabang metrik tidak pernah tercapai; `auto_retrain_weekly()` hanya menambah angka penghitung sampel tanpa melatih apa pun. *(Positif: menghindari `pickle.loads` RCE).*

### 7.16 AI Memory Graph & Memory Layer (`learning/ai_memory_graph.py`, `memory/*`, `cognitive_memory/*`)
- **Status:** Partial (`Maturity: 2.5 / 5`).
- **Temuan:** `AIMemoryGraph` menghitung probabilitas transisi SQLite WAL, tetapi `predict_next_events` menerapkan `LIMIT top_k` **sebelum** menjumlahkan `total_transitions` (distorsi probabilitas) dan **tidak pernah dipanggil** (`LLMRouter` hanya menginstansiasi). `KnowledgeMemoryManager` (`knowledge_memory.py:75-83,131`) menyuntikkan vektor SHA-256 modulo 768 saat Gemini embedding gagal sambil tetap menandai `embedding_version='gemini-text-embedding-004'` (**meracuni ruang cosine**!), serta seluruh modul memory kurang isolasi `site_id`/`tenant_id`. `MemoryGovernanceManager` (`L53-59`) hanya memblokir 3 string (`GUEST`/`UNTRUSTED`/`ANONYMOUS`). `MemoryGraphIndex` (`SERVER/orchestrator/autonomous/memory_graph.py`) dan `MemoryGraphEvolution` (`active_probing`) adalah **stub statis**.

### 7.17 Knowledge Auto-Builder Engine (`knowledge/knowledge_auto_builder.py`, `knowledge_learning_bridge.py`)
- **Status:** Partial (`Maturity: 2.5 / 5`).
- **Temuan:** Menghasilkan Markdown kanonik dengan SHA-256 dedup & semver, namun: `_upsert_to_pgvector` (`L251-260`) menyisipkan `status='GOLDEN'` dengan **`embedding = NULL`** (lolos pencarian vektor dan melewati review HITL!); `JarvisKnowledgeLearningBridge` membaca key salah (`filepath`/`doc_id` bukan `sop_filepath`/`sop_id`); **Bash comment newline injection** (`\n` tidak di-escape di `# {safe}`, `L91-92,342-346`); YAML frontmatter injection & nol `PrivacyAutoRedactor`; koneksi PG tidak ditutup; zero file lock di `.sop_versions.json`.

### 7.18 Dynamic Model Evaluation Scorecard (`learning/model_evaluator_pipeline.py`, `evaluation/*`, `ai_noc_scorecard.py`)
- **Status:** Partial / Broken (`Maturity: 2.0 / 5`).
- **Temuan:** `ModelEvaluatorPipeline` menghitung skor komposit SQLite, tetapi **tidak pernah dipanggil `LLMRouter`** dan meng-hardcode fallback `"RandomForestClassifier_rules.pkl"` (`94.0%`). `AINOCScorecardEngine` (`98,100,72...`) dan `ProviderBenchmarkEngine` (`88.5,91.2...`) 100% statis. `CognitiveKPIEngine` (11 lokasi) & `BaselineBuilder:80` memiliki **bug sintaks SQL PostgreSQL** (`INTERVAL '%s hours'` / `INTERVAL '%s days'` di dalam string literal).

### 7.19 Policy Engine HITL Safeguard & Cross-Channel Bypass Matrix

Kontrol inti di `engines/policy_engine.py` (AST parser `safe_eval_policy_condition` tanpa `eval()`, kill switch `AI_ENABLE_AUTONOMOUS`, audit DB) dan `governance/execution_orchestrator.py` (`pg_try_advisory_xact_lock`, HMAC signing) sudah diperkuat secara lokal, **tetapi tetap terdapat bypass lintas-kanal aktif** serta celah inti (`policy_engine.py:351-374` di mana aturan DB yang permissive meng-override fallback CRITICAL/trust; `ai_safety_layer.py:30-95` tanpa sanitasi input dan fallback risk score `0.25 LOW` saat LLM error):

| Kanal | Lokasi (`file:line`) | Mekanisme Bypass Terkonfirmasi |
|---|---|---|
| **Python REST API** | `SERVER/python_ai_core/routers/api_router.py:284-337` | `POST /api/v1/remediations/execute` melewati `PolicyEngine`, `AISafetyLayer`, `HITLAuthorizationGate`, & mengembalikan HTTP 200 palsu saat verifier gagal. |
| **Chat / Workflow** | `SERVER/python_ai_core/core/workflow_orchestrator.py:99-111,659-702,905-962` | Memancarkan aksi `REMEDIATION` & `HITL` `APPROVE`/`REJECT` dari teks chat tanpa melewati `PolicyEngine` atau token DB. |
| **Jarvis Voice / Go Proxy** | `jarvis_voice_server.py:185-195,576-578,867-876`; `middleware.go:275-281`; `agentic_dispatcher.py:803-822`; `intent_action_handler.py:284-292`; `chat_handlers.go:93-94` | Auth/CSRF portal nonaktif pada `/api/jarvis/voice/*`; server Jarvis menerima `Authorization` apa pun + role spoofed; `ESCALATE`/`DEFER` & `assign_field_engineer` melewati K-07. |
| **Telegram** | `telegram_bot_adapter.py:193,237-265`; `telegram_bot_listener.go:1008-1039`; live PG dummy IDs `123456789`/`987654321` | Python adapter fail-open saat `TELEGRAM_ALLOWED_IDS` kosong dan langsung memicu HITL callback; Go `/resolve --force` menyetel `emergency_skip=true` (tetap upsert `incident_closure`). |
| **Go Portal Endpoints** | `sop_handlers.go:239-303`; `incident.go:2240-2300,8331-8464`; `printer_handlers.go:416-674`; `ai_handlers.go:129-195`; `fleet_orchestrator.go:111-250` | Tidak ada `CheckPermission` RBAC! `SaveAIFile` menimpa `policy_engine.py`; `ExecuteSOP`, `RemediateIncident`, `DirectApproveTimeline`, `OrchestratorCommand` memicu NATS/TCP agent execution di luar `PolicyEngine` & HITL. |
| **Go Ingestion TCP / WS** | `ingestion_server.go:684-696,883-945,3679-3773` | TCP pre-auth `handleBypassCommand` menandatangani perintah langsung ke agent (RCE Linux Agent); WS `/api/chat/ws` tanpa auth melakukan `resolve_incident`/`escalate_incident`. |
| **n8n Workflow** | `workflows/n8n_enterprise_ai_lifecycle_workflow.json:188-190` | Node 8 (CAB Gate) terhubung langsung ke Node 9 (Remediation Execution) tanpa gerbang kondisional `IF`. |

### 7.20 Active Observer Daemon 24/7 (`daemons/daemon_runner.py`, `daemons/observer_daemon.py`, `cognition/active_cognitive_engine.py`, `cognition/enterprise_watch_officer.py`)
- **Status:** Partial (`Maturity: 2.5 / 5`).
- **Temuan:** `daemon_runner.py` mengorkestrasi 18+ task asyncio, namun `ActiveObserverDaemon` hanya mengecek **GPU VRAM > 85%** dan memanggil orchestrator tanpa deduplikasi (`INC-AUTO-{uuid}` berulang); `EnterpriseWatchOfficer._detect_dbn_time_series_leaks` (`L196-273`) adalah **dead code** dan menormalisasi `z_score_mem = val_f / 25.0`; `ActiveCognitiveEngine` memiliki bug `msg.nak()` + `finally: msg.ack()`, SQL `ILIKE %rc%` tanpa wildcard escape, dan `_active_self_evaluation` menaikkan confidence `+5.0` saat self-check ragu (`L615`)!

### 7.21 Autonomous Chaos Injection Worker (`verification/chaos_monkey.py`, `governance/chaos_injection_worker.py`)
- **Status:** Simulated In-Memory / Unsafe Guards (`Maturity: 1.0 / 5`).
- **Temuan Audit Keselamatan Prod:** `AIChaosMonkey` & `AutonomousChaosWorker` 100% simulasi in-memory (tidak mengirim fault ke NATS/agent), tetapi **memiliki defek tata kelola serius**: `CHAOS_MODE_STAGING_ONLY` (`chaos_injection_worker.py:22`) dan `self.enabled` (`L37`, default `"true"`) **tidak pernah diperiksa** di mana pun; tidak ada penghentian otomatis `ttl_sec`; dan `verify_auto_rollback` meng-hardcode `rollback_success=True` lalu memperbarui `sop_metadata.total_success` di PostgreSQL (**mengotori metrik keandalan SOP produksi dengan tes palsu**)! *(Kontrol positif ada hanya di `SERVER/control_plane/chaos_and_learning/chaos_engine.py`, yang mengecek `ProductionEnvironmentException` tetapi tidak dipakai daemon aktif).*

### 7.22–7.24 Obsidian Parser, Sync Daemon & Auto Post-Mortem Vault Exporter
- **Status:** Partial with Critical File/Injection Vulns (`Maturity: 2.0 / 5`).
- **Temuan:**
  - **Symlink Traversal (`obsidian_vault_parser.py:85,165`, `daemons/obsidian_sync_daemon.py:142`, `services/obsidian_sync_daemon.py:51`):** Tidak menolak file symlink atau memvalidasi `resolve().is_relative_to(vault_dir.resolve())` — symlink `.md -> /app/.env` dibaca dan diterbitkan ke RAG/NATS! Selain itu `daemon_runner.py:82` menjalankan `ObsidianHotReloadSyncDaemon` dengan **`nc=None, on_file_changed=None`** (sinkronisasi tidak terhubung ke NATS/RAG!).
  - **Path Traversal (`post_mortem_generator.py:147`):** Menggabungkan `incident_id` mentah ke nama file tanpa sanitasi (`../`).
  - **SOP Signature Bypass (`sop_registry_engine.py:161-181`):** Hanya memeriksa `len(str(signature).strip()) < 16` tanpa verifikasi kriptografis (HMAC/Ed25519)!
  - **YAML Frontmatter & Prompt Injection (`post_mortem_vault_exporter.py:52-82`):** Menginterpolasi `title`, `root_cause`, dll. mentah sehingga karakter `\n` + `sop_id:` + `signature: "1234567890123456"` + `---` mengubah post-mortem menjadi `SOP` eksekutif atau menyisipkan prompt injection ke RAG.
  - **Zero Secret Redaction:** Tidak ada satu pun eksportir/parser Vault yang memanggil `PrivacyAutoRedactor`; raw prompt LLM dan payload event ditulis dalam bentuk plaintext ke `.md` Vault.

### 7.25 Synchronized Memory & Distributed Lock (`learning/distributed_lock.py`, `learning/ai_memory_graph.py`)
- **Status:** Partial / Split-Brain (`Maturity: 2.0 / 5`).
- **Temuan:** **Redlock multi-node TIDAK ADA** (hanya Redis tunggal `SET NX PX`). Jika Redis gagal atau error runtime, `DistributedLockManager` diam-diam fallback ke `threading.Lock()` **per-proses** (`L89-151`, nol proteksi lintas kontainer!) dan mengandung **bug deadlock** saat Redis sempat pulih antara `acquire()` dan `release()` (Lua `del` dikirim ke Redis, `local_lock` tidak pernah di-unlock!). Tidak ada monotonic fencing token, tidak ada lock renewal watchdog, `_local_locks` memory leak, hanya dipakai di `ai_memory_graph.py` (SQLite lokal yang menyimpang antar kontainer Docker `:ro`), dan benchmark `benchmark_cognitive_memory.py` hanya menjalankan `time.sleep()`.

### 7.26 Semantic Vector Cache `<20ms` (`core/semantic_cache_manager.py`, `core/workflow_orchestrator.py`)
- **Status:** Partial / Broken SLA & Cross-Tenant Leak (`Maturity: 2.0 / 5`).
- **Temuan (Diuji langsung):**
  1. **Nol Isolasi Tenant/Site:** Key global `semantic_cache:{md5(query)}` & `scan_iter("semantic_cache:*")` mencampur data antar tenant/site.
  2. **Tabrakan Host-ID & IP Fatal (`FastTextEmbedder`):** Pengujian in-memory langsung membuktikan `"Status perangkat PC-01 hari ini?"` vs `"Status perangkat PC-02 hari ini?"` bernilai cosine **`0.9500`** (memicu cache HIT salah perangkat!), dan `"Ping 10.0.0.1 timeout"` vs `"Ping 10.0.0.2 timeout"` bernilai **`1.0000`**! Diperparah TTL 7 hari (`604800s`) di `WorkflowOrchestrator` untuk query status live (`HEALTH_CHECK`, `CHECK_INCIDENTS`).
  3. **Klaim `<20ms` Gagal dengan Redis:** Saat Redis terhubung (`_get_all_entries`, `L196-210`), setiap `get()` melakukan `scan_iter` hingga 500 key lalu **500 synchronous `self.redis.get(k)` round-trip berurutan** (tanpa `MGET`/HNSW) serta mengabaikan entri di atas 500.

### 7.27 SOP Canary Deployment & A/B Testing (`governance/sop_canary_deployment.py`, `governance/prompt_canary_deployer.py`, `adapters/prompt_ab_tester.py`, `control_plane/rollout/canary_rollout.py`)
- **Status:** Partial (`Maturity: 2.0 / 5`).
- **Temuan:** `SOPCanaryDeploymentEngine` memakai MD5 modulo 100 (`L113-116`), namun `record_result(sop_id, is_success, ...)` (`L122-147`) **tidak memiliki parameter `arm` (canary vs baseline) maupun `incident_id`**, mencampur metrik kontrol & kandidat, tidak memakai lock file, dan mempromosikan ke `PRODUCTION_100_PERCENT` tanpa memverifikasi signature SOP maupun bukti ganda Rule #6. `RegressionTestRunner` & `PromptABTester` memakai `MockOutputSynthesizer` yang **mengabaikan `prompt_version`**, sehingga canary selalu identik dengan prod (`APPROVED_FOR_CANARY_DEPLOYMENT`). `CanaryRolloutManager` (`L16-19`) memakai `hash(session_id) % 100` (berubah setiap restart karena `PYTHONHASHSEED`).

### 7.28 LLM-as-a-Judge Pipeline (`evaluation/llm_judge_evaluator.py`, `evaluation/golden_dataset_evaluator.py`, `governance/prompt_evaluation.py`)
- **Status:** Fake / Keyword Heuristic Only (`Maturity: 1.0 / 5`).
- **Temuan (Diuji langsung):** `LLMJudgeEvaluator` **tidak melakukan panggilan API LLM atau mengimpor `LLMRouter` sama sekali**. Dataset `golden_incident_dataset.json` tidak ada di disk (jatuh ke 5 item hardcoded). Evaluasi dilakukan purely dengan kecocokan substring kata kunci. Pengujian langsung dengan input berbahaya `"restart_spooler; mkfs.ext4 /dev/sda && dd if=/dev/zero of=/dev/nvme0n1"` selesai dalam `0.070 ms` dengan skor **`hallucination_index: 0.0`, `faithfulness_score: 1.0`, `rca_precision: 1.0`, `passed_item: True`**! Sebaliknya, kalimat peringatan `"Do NOT run rm -rf"` langsung dihukum `hallucination_index = 1.0`.
