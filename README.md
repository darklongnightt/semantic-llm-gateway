# semantic-llm-gateway

An OpenAI-compatible, cost-aware Go LLM gateway designed for low P99 latency, predictable spend, and safe cloud failover.

## Architecture Overview

See [docs/rfc/001-gateway-architecture.md](docs/rfc/001-gateway-architecture.md) and [AGENTS.md](AGENTS.md) for full design details and Hexagonal Architecture conventions.

Key capabilities in the gateway design:
- **Two-tier caching:** Exact-match SHA-256 hash lookup + PostgreSQL `pgvector` HNSW cosine similarity cache.
- **Cost-aware routing:** Complexity-based routing between local Ollama (`qwen3.5:4b`) and cloud providers (Gemini / Groq).
- **Tenant isolation & security:** API key auth, RBAC tiers, RPM rate limiting, monthly token budgets, and pre-cloud secret/PII redaction.
- **Resilience & observability:** 3-state circuit breakers with local fallback, plus Prometheus and Grafana dashboards.

## Prerequisites

- Go (`1.23+`, module uses `1.27.4`)
- Docker and Docker Compose
- [Ollama](https://ollama.com) (`brew install ollama`) for local inference (default `LLM_PROVIDER=ollama`), or a `GEMINI_API_KEY` / `GROQ_API_KEY` for cloud routing

## Getting Started

1. **Create your local `.env`** (if you don't already have one):
   ```zsh
   cp .env.example .env
   ```
   Fill in `GEMINI_API_KEY` / `GROQ_API_KEY` as needed.

2. **Install Go module dependencies and local CLI tools** (`mockgen`, `golangci-lint`, `migrate`):
   ```zsh
   make install-deps
   ```

3. **Start local infrastructure** (`postgres` with `pgvector`, `prometheus`, `grafana`):
   ```zsh
   make up
   ```

4. **Run database migrations** (creates `tenants`, `semantic_cache`, `request_logs`, and seeds `dev-basic` / `dev-pro` tenants):
   ```zsh
   make migrate
   ```

5. **Start local Ollama and pull the default model** (skip if using `LLM_PROVIDER=gemini` or `groq` in `.env`):
   ```zsh
   make ollama
   ```

6. **Start the gateway and verify health:**
   ```zsh
   make start
   ```
   In another terminal:
   ```zsh
   curl -i http://localhost:8080/healthz
   ```

7. **Call `/v1/chat/completions`:**
   Non-streaming JSON:
   ```zsh
   curl -s http://localhost:8080/v1/chat/completions \
     -H "Content-Type: application/json" \
     -d '{"messages":[{"role":"user","content":"Say hello in one sentence."}]}'
   ```
   Streaming SSE (`stream: true`):
   ```zsh
   curl -N http://localhost:8080/v1/chat/completions \
     -H "Content-Type: application/json" \
     -d '{"stream":true,"messages":[{"role":"user","content":"Say hello in one sentence."}]}'
   ```

## Make Commands

| Command | Description |
| :--- | :--- |
| `make install-deps` | Download Go modules (`go mod download`) and install `mockgen`, `golangci-lint`, and `migrate` (`-tags 'postgres'`). |
| `make up` | Start Postgres (`5432`), Prometheus (`9090`), and Grafana (`3000`) via Docker Compose. |
| `make down` | Stop and remove the Docker Compose containers. |
| `make migrate` | Apply all pending `*.up.sql` migrations in `migrations/` via `golang-migrate`. |
| `make migrate-down` | Roll back the most recent migration (`down 1`). |
| `make ollama` | Start local `ollama serve` if not already running and pull `OLLAMA_MODEL` (default `qwen3.5:4b`). |
| `make gen` | Regenerate `mockgen` mocks (`go generate ./...`). |
| `make start` | Run the gateway locally (`go run ./cmd/gateway`). |
| `make test` | Run `go vet ./...` and `go test -race ./...`. |

## Endpoints

| Method & Path | Description |
| :--- | :--- |
| `GET /healthz` | Checks PostgreSQL connectivity (`pgxpool.Ping` via `IHealthService`). Returns `200 OK` (`{"status":"ok"}`) when healthy or `503 Service Unavailable` (`{"status":"unavailable"}`) on failure. |
| `POST /v1/chat/completions` | OpenAI-compatible chat completion endpoint supporting both JSON and `stream: true` SSE responses. Validates the request (4 MiB body limit, non-empty `messages`, falls back to the configured default model) and forwards to the active `LLM_PROVIDER` (`ollama`, `gemini`, or `groq`). |
