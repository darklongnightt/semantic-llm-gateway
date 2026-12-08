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

5. **Start the gateway and verify health:**
   ```zsh
   make run
   ```
   In another terminal:
   ```zsh
   curl -i http://localhost:8080/healthz
   ```

## Make Commands

| Command | Description |
| :--- | :--- |
| `make install-deps` | Download Go modules (`go mod download`) and install `mockgen`, `golangci-lint`, and `migrate` (`-tags 'postgres'`). |
| `make up` | Start Postgres (`5432`), Prometheus (`9090`), and Grafana (`3000`) via Docker Compose. |
| `make down` | Stop and remove the Docker Compose containers. |
| `make migrate` | Apply all pending `*.up.sql` migrations in `migrations/` via `golang-migrate`. |
| `make migrate-down` | Roll back the most recent migration (`down 1`). |
| `make gen` | Regenerate `mockgen` mocks (`go generate ./...`). |
| `make run` | Run the gateway locally (`go run ./cmd/gateway`). |
| `make test` | Run `go vet ./...` and `go test -race ./...`. |
