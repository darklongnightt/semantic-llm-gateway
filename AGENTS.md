# AGENTS.md — `semantic-llm-gateway`

## Project Overview
OpenAI-compatible cost-aware Go LLM gateway (`POST /v1/chat/completions`) with two-tier caching (SHA-256 + `pgvector`), deterministic complexity routing (local Ollama + cloud providers), tenant RBAC/budgets, pre-cloud secret redaction, and 3-state circuit breakers.
Read `docs/rfc/001-gateway-architecture.md` before making architectural changes.

## Hexagonal Architecture (Ports & Adapters) & Folder Structure
Enforce strict inward dependency inversion (no import cycles):
- `cmd/gateway/`: Composition root (`main.go` wires DB pool, outbound adapters, core services, inbound HTTP handlers, graceful shutdown; `config.go` loads env configuration).
- `internal/model/`: Core domain structs, sentinel errors (`ErrBudgetExceeded`, `ErrCircuitOpen`, etc.), and cross-layer error types (e.g., `ProviderError`) so `handler` and `service` never import `repo` or `provider`. Zero imports of other `internal/` packages.
- `internal/service/` **(Application Core + Ports)**:
  - Defines **Inbound Ports** (e.g., `IGatewayService`) and **Outbound Ports** (e.g., `ITenantRepo`, `ICacheRepo`, `IAuditRepo`, `ILLMProvider`, `IEmbedder`) as consumer-owned interfaces.
  - Implements core orchestration (`GatewayService`) using domain helpers (`router`, `resilience`, `security`, `telemetry`).
  - **STRICT RULE:** `internal/service` MUST NEVER import `internal/handler`, `internal/repo`, `internal/provider`, `pgx`, or HTTP transport packages.
- `internal/handler/` **(Inbound / Driving Adapter)**: `net/http` routers and handlers. All HTTP endpoints (including pass-through routes like `/v1/chat/completions`) MUST live here and flow `handler -> service -> repo/provider`—do NOT create separate inbound packages (e.g., `internal/proxy/`) or bypass `internal/service/`. Parse/validate requests, invoke `service` inbound ports ONLY, map domain errors to HTTP status/SSE responses. Never import `internal/repo` or `internal/provider`.
- `internal/repo/` **(Outbound / Driven Adapter)**: PostgreSQL + `pgvector` (`pgx/v5`) structs (`TenantRepo`, `CacheRepo`, `AuditRepo`) implicitly satisfying `service` repo ports.
- `internal/provider/` **(Outbound / Driven Adapter)**: External AI client structs (`OllamaProvider`, `GeminiProvider`, `GroqProvider`, `OllamaEmbedder`) implicitly satisfying `service` provider ports.
- `internal/router/`, `internal/resilience/`, `internal/security/`, `internal/telemetry/`: Core domain engines (complexity scorer, 3-state circuit breakers, PII/secret redactor, Prometheus/OTel metrics).
- `internal/utils/`: Globally shared, pure, stateless helpers in package `utils` with contextual filenames (`hash.go`, `http.go`, `redact.go`, `tokens.go`). Must only import Go stdlib (or `internal/model` if strictly needed).
- `migrations/` & `docs/rfc/`: Numbered SQL migrations and architecture RFCs.

## Conventions & Craftsmanship
- **Go-idiomatic naming & clarity:** Use concise, intention-revealing, Go-idiomatic names (avoid overly verbose Java-style identifiers) and small, single-responsibility functions so code is self-documenting.
- **Why over What (no verbose comments):** Do NOT narrate *what* or *how* code executes. Add comments ONLY when necessary to explain *why*—unconventional choices, business rules, domain quirks, architectural trade-offs, non-obvious edge cases, external API workarounds, or directives (`//go:generate`, `//go:build`).
- **Interface vs. concrete naming:** Prefix interfaces with `I` and drop the `I` for concrete structs (e.g., port interface `IUserRepo` -> adapter struct `UserRepo`; `IGatewayService` -> `GatewayService`).
- **1-to-1 test files:** Pair every `<name>.go` containing functions/methods with `<name>_test.go` in the same package (unit tests strictly for `<name>.go`). Put DB/Docker integration tests in `<name>_integration_test.go` with `//go:build integration`.
- **Mocking (`mockgen`):** Place `//go:generate go run go.uber.org/mock/mockgen -source=<file>.go -destination=mocks/mock_<file>.go -package=mocks` on port interface files in `internal/service/`. Regenerate via `go generate ./...` whenever a port changes.
- **Migrations (`golang-migrate`):** Use paired `<NNN>_<descriptive_action>.up.sql` and `.down.sql` files (one table/seed per pair) with idempotent SQL.
- **Shared helpers (`internal/utils`):** Place reusable, stateless helpers (JSON/SSE framing, error mapping, hashing, redaction, token math) in `internal/utils/<context>.go` rather than duplicating them across handlers or adapters.

## Testing Rules
- **Unit tests:** MUST use Go table-driven tests (`tests := []struct{ name string; ... }`) with `t.Run(tc.name, ...)` and `internal/service/mocks`:
  - `handler` tests mock inbound ports (`IGatewayService`, etc.).
  - `service` tests mock outbound ports (`I...Repo`, `ILLMProvider`, `IEmbedder`).
  - `provider` tests use `net/http/httptest.Server` to verify payload normalization and SSE translation.
  - Keep unit tests 100% offline and deterministic.
- **Integration tests:** Tag Docker/PostgreSQL adapter tests in `internal/repo/` with `//go:build integration` so `go test -race ./...` always runs cleanly offline.
- **Concurrency:** All caches, circuit breakers, and async workers must pass `go test -race ./...` and honor `context.Context` cancellation.

## Go & LLM Integration Idioms
- Target Go 1.23+ stdlib (`net/http` method routing, `log/slog` structured JSON logs, `errors.Is` / `errors.As`).
- Wrap errors with context (`fmt.Errorf("gateway completion: %w", err)`). Never ignore returned errors.
- **Ollama Adapter:** Call Ollama's native `/api/chat` (not `/v1/chat/completions`) so `think: false` can be enforced on `qwen3.5:4b` for low-latency routes.
- **Cloud Adapters:** Normalize payloads per provider (e.g., strip unsupported OpenAI fields like `store` or `stream_options` for Gemini's OpenAI-compatible endpoint).

## Agent Workflow
- Keep diffs scoped to the current vertical slice; do not refactor unrelated packages without asking.
- After edits, run `go generate ./...`, `go vet ./...`, and `go test -race ./...`.