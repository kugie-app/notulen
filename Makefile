.PHONY: help bootstrap up down dev api worker migrate sqlc test test-go test-web smoke lint build

help: ## Show targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-12s\033[0m %s\n", $$1, $$2}'

bootstrap: ## Install deps and start local services
	pnpm install
	cd apps/api && go mod download
	docker compose up -d

up: ## Start Postgres, Electric, Mailpit and S3 locally
	docker compose up -d

down: ## Stop local services
	docker compose down

migrate: ## Apply database migrations
	cd apps/api && go run ./cmd/notulen migrate

api: ## Run the API (http://localhost:8080)
	cd apps/api && go run ./cmd/notulen api

worker: ## Run the background worker
	cd apps/api && go run ./cmd/notulen worker

dev: migrate ## Run API, worker and web app together
	@trap 'kill 0' EXIT; \
	(cd apps/api && go run ./cmd/notulen api) & \
	(cd apps/api && go run ./cmd/notulen worker) & \
	pnpm --filter @notulen/web dev

sqlc: ## Regenerate typed queries after editing internal/db/queries or migrations
	cd apps/api && sqlc generate

test-go: ## Go tests against the local Postgres
	cd apps/api && go vet ./... && go test -race -count=1 ./...

test-web: ## Typecheck and build the web app
	pnpm -w turbo run typecheck build

test: test-go test-web ## Everything

smoke: ## Smoke test a running API
	./scripts/smoke.sh
