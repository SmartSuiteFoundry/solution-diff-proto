.PHONY: backend frontend db-up db-down

backend:
	cd backend && go run ./cmd/api

frontend:
	cd frontend && npm run dev

db-up:
	docker compose -f deployments/docker/docker-compose.yml up -d

db-down:
	docker compose -f deployments/docker/docker-compose.yml down
