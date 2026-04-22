# PharmaOps

Integrated management platform for pharmaceutical compliance and talent operations.
Air-gapped intranet deployment: a single Go binary serves the Vue 3 SPA and exposes
`/api/v1` REST endpoints backed by MySQL 8.

See [`../docs/design.md`](../docs/design.md) for the architecture and
[`../docs/questions.md`](../docs/questions.md) for the business-logic decisions.

## Layout

```
repo/
├── backend/    Go 1.22 + Gin API, migrations, storage, scheduler
└── frontend/   Vue 3 + Pinia + Vite SPA
```

## Prerequisites

- Go 1.22+
- Node 20+ / npm 10+
- MySQL 8

## Quickstart

### Docker (recommended)

```bash
docker compose up --build                 # MySQL + backend + frontend
# UI  http://localhost:5173
# API http://localhost:8080/api/v1
```

### Local

```bash
# 1. Database
mysql -u root -p < backend/migrations/0001_init.sql
mysql -u root -p < backend/migrations/0002_seed.sql

# 2. Backend
cd backend
cp config.example.yaml config.yaml
go run ./cmd/server

# 3. Frontend (separate terminal)
cd frontend
npm install
npm run dev          # http://localhost:5173 proxies /api to :8080
```

### Tests

```bash
./run_tests.sh                            # backend + frontend
./run_tests.sh --backend-only
./run_tests.sh --frontend-only
```

For production, build the SPA and embed it:

```bash
cd frontend && npm run build          # emits frontend/dist
cd ../backend && go build ./cmd/server
./server --config config.yaml         # serves /api/v1 and / (static)
```

## Default accounts (seed)

| Username   | Password       | Role                   |
|------------|----------------|------------------------|
| admin      | Admin!2345     | system_admin           |
| compliance | Compliance!1   | compliance_admin       |
| recruiter  | Recruit!1234   | recruitment_specialist |
| specialist | Specialist!1   | business_specialist    |

Change the defaults before the first real deployment.
