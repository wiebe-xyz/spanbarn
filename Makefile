SHELL := /bin/sh
.DEFAULT_GOAL := help

SPEC_DIR := specs/001-telemetry-aggregator
LOCAL_DIRS := .cache var
FIND_PRUNE := \( -path './.git' -o -path './.cache' -o -path './.claude' -o -path '*/node_modules' -o -path '*/dist' -o -path '*/build' -o -path '*/.venv' \) -prune -o
# The Go caches stay off the machine's default, where another repo's
# go clean -modcache can break a build. A repo's worktrees share one copy: it is
# about 2.5 GiB per tree otherwise, and go locks both caches for concurrent use.
GIT_COMMON_DIR := $(shell git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)
GO_CACHE_ROOT := $(if $(GIT_COMMON_DIR),$(dir $(GIT_COMMON_DIR)).cache,$(CURDIR)/.cache)
export XDG_CACHE_HOME := $(CURDIR)/.cache
export GOCACHE := $(GO_CACHE_ROOT)/go-build
export GOMODCACHE := $(GO_CACHE_ROOT)/go-mod

.PHONY: help setup test lint build dev docker-build spec-check quality-gate quality-gate-update quality-gate-test secret-scan

help:
	@printf '%s\n' \
		'SpanBarn targets:' \
		'  setup        bootstrap local tooling when manifests exist' \
		'  test         run spec checks plus available language tests' \
		'  lint         run available linters and static checks' \
		'  quality-gate enforce coverage/complexity/file-length/duplication baselines (Go, web, Python SDK)' \
		'  quality-gate-update  refresh the count baselines in scripts/quality-thresholds.conf' \
		'  quality-gate-test    run the gate scripts own tests' \
		'  secret-scan          scan git history for secrets (gitleaks, blocking)' \
		'  build        run available build checks' \
		'  dev          start the local compose stack if available' \
		'  docker-build build placeholder images when Dockerfiles exist' \
		'  spec-check   verify the current spec-first scaffolding'

setup:
	@set -eu; \
	for dir in $(LOCAL_DIRS) $(GOCACHE) $(GOMODCACHE); do mkdir -p "$$dir"; done; \
	found=0; \
	for mod in $$(find . $(FIND_PRUNE) -name go.mod -print 2>/dev/null); do \
		found=1; \
		dir=$$(dirname "$$mod"); \
		echo "[setup] go $$dir"; \
		(cd "$$dir" && go mod download); \
	done; \
	if [ -f pnpm-workspace.yaml ]; then \
		found=1; \
		echo "[setup] node (pnpm workspace)"; \
		corepack enable; \
		pnpm install --frozen-lockfile; \
	fi; \
	for py in $$(find . $(FIND_PRUNE) \( -name pyproject.toml -o -name requirements.txt \) -print 2>/dev/null); do \
		found=1; \
		dir=$$(dirname "$$py"); \
		echo "[setup] python $$dir"; \
		if [ -f "$$dir/pyproject.toml" ]; then \
			(cd "$$dir" && python3 -m pip install -e .); \
		else \
			(cd "$$dir" && python3 -m pip install -r requirements.txt); \
		fi; \
	done; \
	if [ "$$found" -eq 0 ]; then echo "[setup] no manifests found yet"; fi

spec-check:
	@set -eu; \
	for file in \
		$(SPEC_DIR)/spec.md \
		$(SPEC_DIR)/plan.md \
		$(SPEC_DIR)/tasks.md \
		$(SPEC_DIR)/data-model.md \
		$(SPEC_DIR)/contracts/ingest-api.yaml; do \
		test -f "$$file"; \
	done

test: spec-check
	@set -eu; \
	for dir in $(GOCACHE) $(GOMODCACHE); do mkdir -p "$$dir"; done; \
	found=0; \
	for mod in $$(find . $(FIND_PRUNE) -name go.mod -print 2>/dev/null); do \
		found=1; \
		dir=$$(dirname "$$mod"); \
		if find "$$dir" -name '*.go' -print -quit | grep -q .; then \
			echo "[test] go $$dir"; \
			(cd "$$dir" && go test -p 2 ./...); \
			if [ -d "$$dir/internal/repository" ]; then \
				(cd "$$dir" && SPANBARN_TEST_LAYOUT=split go test -p 2 ./internal/repository/...); \
			fi; \
		fi; \
	done; \
	if [ -f pnpm-workspace.yaml ]; then \
		found=1; \
		echo "[test] node (pnpm workspace)"; \
		pnpm -r --if-present run test; \
	fi; \
	for py in $$(find . $(FIND_PRUNE) \( -name pyproject.toml -o -name requirements.txt \) -print 2>/dev/null); do \
		found=1; \
		dir=$$(dirname "$$py"); \
		if find "$$dir" \( -name 'test_*.py' -o -name '*_test.py' -o -path '*/tests/*.py' \) -print -quit | grep -q .; then \
			echo "[test] python $$dir"; \
		fi; \
		if find "$$dir" \( -name 'test_*.py' -o -name '*_test.py' -o -path '*/tests/*.py' \) -print -quit | grep -q . && command -v pytest >/dev/null 2>&1; then \
			(cd "$$dir" && PYTHONPATH=src pytest); \
		elif find "$$dir" -name '*.py' -print -quit | grep -q .; then \
			(cd "$$dir" && PYTHONPATH=src python3 -m unittest discover); \
		fi; \
	done; \
	if [ "$$found" -eq 0 ]; then echo "[test] no code manifests found yet"; fi

# staticcheck is pinned in scripts/staticcheck-gate.py, which ci.yml (code, on
# every PR and in the merge queue) and build-and-test.yml (quality-backend) run
# too, so a finding fails locally before it can reach main.

lint:
	@set -eu; \
	for dir in $(GOCACHE) $(GOMODCACHE); do mkdir -p "$$dir"; done; \
	found=0; \
	for mod in $$(find . $(FIND_PRUNE) -name go.mod -print 2>/dev/null); do \
		found=1; \
		dir=$$(dirname "$$mod"); \
		if find "$$dir" -name '*.go' -print -quit | grep -q .; then \
			echo "[lint] go $$dir"; \
			(cd "$$dir" && go vet -p 2 ./...); \
			python3 scripts/staticcheck-gate.py "$$dir"; \
			if [ -f "$$dir/.golangci.yml" ]; then \
				(cd "$$dir" && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0 run --allow-parallel-runners ./...); \
			fi; \
			formatted=$$(cd "$$dir" && find . $(FIND_PRUNE) -name '*.go' -print0 | xargs -0 gofmt -l); \
			if [ -n "$$formatted" ]; then \
				printf '%s\n' "$$formatted"; \
				exit 1; \
			fi; \
		fi; \
	done; \
	if [ -f pnpm-workspace.yaml ]; then \
		found=1; \
		echo "[lint] node (pnpm workspace)"; \
		pnpm -r --if-present run lint; \
	fi; \
	for py in $$(find . $(FIND_PRUNE) \( -name pyproject.toml -o -name requirements.txt \) -print 2>/dev/null); do \
		found=1; \
		dir=$$(dirname "$$py"); \
		echo "[lint] python $$dir"; \
		if command -v ruff >/dev/null 2>&1; then \
			(cd "$$dir" && ruff check .); \
		else \
			(cd "$$dir" && python3 -m compileall .); \
		fi; \
	done; \
	if [ "$$found" -eq 0 ]; then echo "[lint] no code manifests found yet"; fi

quality-gate:
	@set -eu; \
	for dir in $(GOCACHE) $(GOMODCACHE); do mkdir -p "$$dir"; done; \
	bash scripts/quality-gate.sh

# The only escape hatch. Rewrites the count baselines in
# scripts/quality-thresholds.conf from the current tree, and the boundaries and
# infra baselines from the current scan. Commit the diff — that is what makes a
# threshold change reviewable.
quality-gate-update:
	@set -eu; \
	for dir in $(GOCACHE) $(GOMODCACHE); do mkdir -p "$$dir"; done; \
	bash scripts/quality-gate.sh --update-baseline

quality-gate-test:
	@set -eu; \
	for dir in $(GOCACHE) $(GOMODCACHE); do mkdir -p "$$dir"; done; \
	bash scripts/quality-lib.test.sh; \
	bash scripts/quality-size.test.sh; \
	bash scripts/e2e-targets.test.sh; \
	sh scripts/diff-coverage.test.sh; \
	bash scripts/tests/secret-scan.test.sh; \
	go test -p 2 ./scripts/...

secret-scan:
	@SECRET_SCAN_MODE=enforce SECRET_SCAN_MIN_COMMITS=350 bash scripts/secret-scan.sh history

build:
	@set -eu; \
	for dir in $(GOCACHE) $(GOMODCACHE); do mkdir -p "$$dir"; done; \
	found=0; \
	for mod in $$(find . $(FIND_PRUNE) -name go.mod -print 2>/dev/null); do \
		found=1; \
		dir=$$(dirname "$$mod"); \
		if find "$$dir" -name '*.go' -print -quit | grep -q .; then \
			echo "[build] go $$dir"; \
			(cd "$$dir" && go build -p 2 ./...); \
		fi; \
	done; \
	if [ -f pnpm-workspace.yaml ]; then \
		found=1; \
		echo "[build] node (pnpm workspace)"; \
		pnpm -r --if-present run build; \
	fi; \
	for py in $$(find . $(FIND_PRUNE) \( -name pyproject.toml -o -name requirements.txt \) -print 2>/dev/null); do \
		found=1; \
		dir=$$(dirname "$$py"); \
		echo "[build] python $$dir"; \
		if [ -f "$$dir/pyproject.toml" ]; then \
			if python3 -c 'import build' >/dev/null 2>&1; then \
				(cd "$$dir" && python3 -m build); \
			else \
				echo "[build] python build tool missing in $$dir"; \
			fi; \
		else \
			(cd "$$dir" && python3 -m compileall .); \
		fi; \
	done; \
	if [ "$$found" -eq 0 ]; then echo "[build] no code manifests found yet"; fi

dev:
	@set -eu; \
	if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1 && docker info >/dev/null 2>&1; then \
		docker compose up --build; \
	else \
		echo "docker compose is not available yet"; \
	fi

docker-build:
	@set -eu; \
	if ! command -v docker >/dev/null 2>&1 || ! docker info >/dev/null 2>&1; then echo "[docker-build] docker is not available"; exit 0; fi; \
	found=0; \
	if [ -f deploy/docker/service.Dockerfile ]; then \
		found=1; \
		docker build -f deploy/docker/service.Dockerfile -t spanbarn/service:local .; \
	fi; \
	if [ -f deploy/docker/web.Dockerfile ]; then \
		found=1; \
		docker build -f deploy/docker/web.Dockerfile -t spanbarn/web:local .; \
	fi; \
	if [ "$$found" -eq 0 ]; then echo "[docker-build] no Dockerfiles found yet"; fi
