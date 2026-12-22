-include .env
export

GO_BIN := $(shell go env GOBIN)
ifeq ($(strip $(GO_BIN)),)
GO_BIN := $(shell go env GOPATH)/bin
endif
export PATH := $(GO_BIN):$(PATH)

POSTGRES_HOST_VAL := $(or $(strip $(POSTGRES_HOST)),localhost)
POSTGRES_PORT_VAL := $(or $(strip $(POSTGRES_PORT)),5432)
POSTGRES_USER_VAL := $(or $(strip $(POSTGRES_USER)),gateway)
POSTGRES_PASSWORD_VAL := $(or $(strip $(POSTGRES_PASSWORD)),gateway)
POSTGRES_DB_VAL := $(or $(strip $(POSTGRES_DB)),semantic_gateway)
POSTGRES_SSLMODE_VAL := $(or $(strip $(POSTGRES_SSLMODE)),disable)
MIGRATE_DB_URL := postgres://$(POSTGRES_USER_VAL):$(POSTGRES_PASSWORD_VAL)@$(POSTGRES_HOST_VAL):$(POSTGRES_PORT_VAL)/$(POSTGRES_DB_VAL)?sslmode=$(POSTGRES_SSLMODE_VAL)
OLLAMA_MODEL_VAL := $(or $(strip $(OLLAMA_MODEL)),qwen3.5:4b)

.PHONY: up down migrate migrate-down gen run test install-deps ollama

up:
	docker compose up -d

down:
	docker compose down

migrate:
	@command -v migrate >/dev/null 2>&1 || { echo "migrate not found; run 'make install-deps' first." >&2; exit 1; }
	migrate -path migrations -database "$(MIGRATE_DB_URL)" up

migrate-down:
	@command -v migrate >/dev/null 2>&1 || { echo "migrate not found; run 'make install-deps' first." >&2; exit 1; }
	migrate -path migrations -database "$(MIGRATE_DB_URL)" down 1

gen:
	go generate ./...

start:
	go run ./cmd/gateway

test:
	go vet ./... && go test -race ./...

install-deps:
	go mod download
	go install go.uber.org/mock/mockgen@v0.6.0
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest
	go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest

ollama:
	@command -v ollama >/dev/null 2>&1 || { echo "ollama not found; install from https://ollama.com or 'brew install ollama'" >&2; exit 1; }
	@if ! ollama list >/dev/null 2>&1; then \
		echo "Starting Ollama server in background (logs: /tmp/ollama.log)..."; \
		nohup ollama serve >/tmp/ollama.log 2>&1 & \
		for i in 1 2 3 4 5; do ollama list >/dev/null 2>&1 && break; sleep 1; done; \
	fi
	ollama pull $(OLLAMA_MODEL_VAL)

ollama-ping:
	curl -i http://localhost:11434/api/tags