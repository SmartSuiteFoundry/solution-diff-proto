# SmartMan

Scaffold for the SmartSuite Manifest Prototype.

## Layout
- `backend`: Go API service, schema bootstrap, SmartSuite integration points.
- `frontend`: React + TypeScript UI shell.
- `deployments/docker`: Docker Compose for local Postgres.
- `docs`: project docs.

## Prerequisites
- Docker Desktop (for Postgres)
- Go 1.23+
- Node.js 20+ (npm included)

## Quick Start
1. Copy env files:
   - `copy backend/.env.example backend/.env`
   - `copy frontend/.env.example frontend/.env`
2. Start Postgres:
   - `docker compose -f deployments/docker/docker-compose.yml up -d`
3. Run backend:
   - `cd backend && go run ./cmd/api`
4. Run frontend:
   - `cd frontend && npm install && npm run dev`
5. Open UI:
   - `http://localhost:5173`

## Testable Flow
1. In Step 1, enter token and click `Test + Save Credentials`.
2. In Step 2, click `Load Workspaces`.
3. Choose source/destination workspaces.
4. Enter comma-separated source solution names (scaffold input).
5. Click `Create Run` and verify it appears in `Recent Runs`.

## Current Status
Phase 1 scaffold is testable end-to-end for credential validation, workspace discovery, and persisted run creation. Solution metadata retrieval/diff generation is the next phase.
