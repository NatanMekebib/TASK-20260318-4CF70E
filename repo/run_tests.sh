#!/usr/bin/env bash
# Run backend and frontend test suites. Exits non-zero on any failure.
# Flags:
#   --backend-only   run only Go tests
#   --frontend-only  run only SPA tests
#   --no-install     skip `npm ci` (assumes node_modules is populated)

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BACKEND_DIR="$ROOT_DIR/backend"
FRONTEND_DIR="$ROOT_DIR/frontend"

run_backend=1
run_frontend=1
install_frontend=1

for arg in "$@"; do
    case "$arg" in
        --backend-only)  run_frontend=0 ;;
        --frontend-only) run_backend=0 ;;
        --no-install)    install_frontend=0 ;;
        -h|--help)
            grep -E '^#' "$0" | sed 's/^# \{0,1\}//'
            exit 0
            ;;
        *)
            echo "unknown flag: $arg" >&2
            exit 2
            ;;
    esac
done

status=0

if [ "$run_backend" = "1" ]; then
    echo "== backend: go vet + go test =="
    (
        cd "$BACKEND_DIR"
        go vet ./...
        go test ./... -race -count=1
    ) || status=$?
fi

if [ "$run_frontend" = "1" ]; then
    echo "== frontend: lint + unit tests =="
    (
        cd "$FRONTEND_DIR"
        if [ "$install_frontend" = "1" ]; then
            if [ -f package-lock.json ]; then
                npm ci --no-audit --no-fund
            else
                npm install --no-audit --no-fund
            fi
        fi
        npm run lint --if-present
        npm test --silent -- --run
    ) || status=$?
fi

if [ "$status" -ne 0 ]; then
    echo "run_tests: one or more suites failed (exit $status)" >&2
fi
exit "$status"
