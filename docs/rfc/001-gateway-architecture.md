# RFC-001: Semantic LLM Gateway Architecture

## Status
Accepted

## Context
LLM-backed services suffer from high P99 latency (1–5s+ upstream calls), unpredictable token spend, single-provider rate limits (HTTP 429/5xx), and accidental secret/PII leakage to external APIs.

`semantic-llm-gateway` is an OpenAI-compatible Go reverse proxy designed to reduce P99 latency and token cost via two-tier caching and complexity-based routing, while enforcing tenant budgets, security redaction, and circuit-breaker failover.

## Goals
1. **OpenAI-Compatible Ingress:** Expose `POST /v1/chat/completions` (streaming SSE & non-streaming JSON).
2. **Two-Tier Caching:** Exact-match SHA-256 hash lookup (L1) + `pgvector` cosine similarity lookup (L2, threshold >= 0.92).
3. **Cost-Aware Routing:** Deterministic complexity scoring routing Simple queries to local Ollama (`qwen3.5:4b`, `think: false`) and Complex queries to cloud APIs (Groq / Gemini Flash).
4. **Tenant Security & Isolation:** API key auth, RBAC tier enforcement, token-bucket RPM rate limits, monthly token budgets, and pre-cloud secret/PII redaction.
5. **Resilience:** Per-provider 3-state circuit breakers (`Closed -> Open -> Half-Open`) with automatic failover down to local Ollama.
6. **Observability:** Prometheus metrics (P50/P95/P99 latency, cache hit rate, simulated USD saved, circuit state) + OpenTelemetry tracing.

## Non-Goals (v1)
- Multi-region active-active cache replication.
- Fine-tuning or hosting custom model weights inside the Go binary.
- Dynamic prompt rewriting / RAG document ingestion (gateway handles inference routing, not knowledge-base indexing).

## Request Lifecycle
Client -> Auth & RBAC -> Rate Limiter & Budget Check -> Cache Lookup (L1 Hash -> L2 pgvector)
  |-- [Cache Hit]  --> Return cached response + record telemetry (<20ms target)
  |-- [Cache Miss] --> Complexity Router -> Select Primary + Fallback Providers
        |-- [Target = Cloud] --> Secret/PII Redaction -> Upstream Call (Circuit Breaker) -> Re-hydrate
        |-- [Target = Local] --> Ollama `/api/chat` (`think: false` for fast tier)
        --> Async store in `semantic_cache` (if cacheable) + `request_logs`

## Key Architectural Decisions & Trade-offs
1. **PostgreSQL (`pgvector`) over separate Redis + Pinecone:** Reduces operational footprint to one stateful service (fits comfortably in 16GB dev RAM alongside local LLMs) while supporting ACID tenant budgets + HNSW vector similarity.
2. **Ollama Native `/api/chat` Adapter:** Calling `/api/chat` instead of Ollama's `/v1` shim allows explicit `think: false` control on `qwen3.5:4b`, preventing hidden reasoning-token latency spikes on simple/routed requests.
3. **Cloud Payload Normalization:** Cloud adapters normalize OpenAI payloads (e.g., stripping unsupported `store` / `stream_options` fields for Gemini's OpenAI-compatible endpoint).
4. **Cache Bypass Rules:** Skip caching when `temperature > 0.3`, `tools` are supplied, `stream: true` (for L2 v1, or cache assembled response post-stream), or `Cache-Control: no-cache` is set.