# golua54 — Makefile
# Windows users may run the underlying `go` commands directly; Make is not the
# only entry point (see CLAUDE.md §4).

GO      ?= go
GOFLAGS ?=
# Host executable suffix (empty on linux/darwin, ".exe" on Windows) — the
# CLI binaries carry it so Windows hosts get proper .exe artifacts (and
# cmd.exe can execute the quoted paths the official suite spawns).
GOEXE   := $(shell $(GO) env GOEXE)
PKG     := ./...
CMD     := ./cmd/lua ./cmd/luac
COVERAGE_TARGET := 85
FUZZTIME ?= 30s

.DEFAULT_GOAL := help

.PHONY: help init build test test-unit test-integration test-conformance \
        test-differential test-regression test-race fuzz bench coverage \
        lint fmt vet check clean docs release ci-local

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'

init: ## Verify toolchain and prepare local reference (official Lua, outside repo)
	@$(GO) version
	@command -v git >/dev/null && git --version
	@echo "Reference Lua setup (optional): ./scripts/setup-reference.sh"

build: ## Build all packages and CLI binaries (bin/lua[.exe], bin/luac[.exe])
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) $(PKG)
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -o bin/lua$(GOEXE) ./cmd/lua
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -o bin/luac$(GOEXE) ./cmd/luac

test: test-unit ## Run all Go tests (./... superset: unit + integration; regression included when populated)

test-unit: ## Run all Go tests (unit level)
	CGO_ENABLED=0 $(GO) test $(GOFLAGS) -count=1 $(PKG)

test-integration: ## Run end-to-end integration tests
	CGO_ENABLED=0 $(GO) test $(GOFLAGS) -count=1 -tags=integration ./tests/integration/...

test-conformance: ## Run official Lua test suite (requires reference build; SKIPs otherwise)
	@./scripts/test-conformance.sh

test-differential: ## Run differential tests against official Lua (requires reference; SKIPs otherwise)
	@./scripts/test-differential.sh

test-regression: ## Run regression tests (landing zone per workflow.md §5; tolerant while empty)
	@if go list ./tests/regression/... 2>/dev/null | grep -q .; then \
		CGO_ENABLED=0 $(GO) test $(GOFLAGS) -count=1 ./tests/regression/...; \
	else \
		echo "tests/regression: no packages yet — landing zone per workflow.md §5 (see tests/regression/README.md)"; \
	fi

test-race: ## Run tests with -race (CGO allowed for tooling, production stays pure Go)
	$(GO) test $(GOFLAGS) -race -count=1 $(PKG)

# Go's fuzzer refuses "-fuzz matches more than one fuzz test", so the
# bare default sweeps each target in turn (FUZZTIME applies per target).
FUZZTARGETS := FuzzLexer FuzzParser FuzzNumeric FuzzCompiler FuzzChunkLoad \
               FuzzPattern FuzzPack FuzzUTF8 FuzzTable FuzzBudget

fuzz: ## Run fuzz targets for a short period (override with FUZZTIME/FUZZTARGET)
ifeq ($(FUZZTARGET),)
	@for t in $(FUZZTARGETS); do \
		echo "== $$t ($(FUZZTIME)) =="; \
		CGO_ENABLED=0 $(GO) test $(GOFLAGS) -run=Fuzz -fuzz=$$t -fuzztime=$(FUZZTIME) ./tests/fuzz/ || exit 1; \
	done
else
	CGO_ENABLED=0 $(GO) test $(GOFLAGS) -run=Fuzz -fuzz=$(FUZZTARGET) -fuzztime=$(FUZZTIME) ./tests/fuzz/
endif

bench: ## Run benchmarks
	CGO_ENABLED=0 $(GO) test $(GOFLAGS) -run=^$$ -bench=. -benchmem $(PKG)

coverage: ## Generate coverage profile and print function summary
	CGO_ENABLED=0 $(GO) test $(GOFLAGS) -coverprofile=coverage.out $(PKG)
	@$(GO) tool cover -func=coverage.out | tail -1
	@echo "Target: global >= $(COVERAGE_TARGET)%"

lint: vet ## Static analysis (go vet; staticcheck/golangci-lint tracked in TASKS.md)

fmt: ## Format all Go code
	$(GO) fmt $(PKG)

fmt-check: ## Fail if any file is not gofmt-clean
	@out=$$(gofmt -l . ); if [ -n "$$out" ]; then echo "not gofmt-clean:"; echo "$$out"; exit 1; fi; echo "gofmt clean"

vet: ## go vet
	$(GO) vet $(PKG)

check: fmt-check lint test ## Full local gate: fmt + vet + tests

clean: ## Remove build/test artifacts
	rm -rf bin/ dist/ coverage.out coverage.html
	$(GO) clean -testcache 2>/dev/null || true

docs: ## Validate documentation presence
	@for f in README.md README.zh-CN.md docs/ROADMAP.md docs/TASKS.md \
	          docs/PROGRESS.md docs/KNOWN_ISSUES.md CHANGELOG.md; do \
	  test -f "$$f" || { echo "missing $$f"; exit 1; }; \
	done; echo "docs present"

ci-local: ## Replay the GitHub CI flows locally (jobs: CI_LOCAL_JOBS="test race ..."; default all; FUZZTIME/RELEASE_VERSION/CI_LOCAL_FUZZ_PARALLEL via script env)
	@./scripts/ci-local.sh $(CI_LOCAL_JOBS)

release: ## Build release artifacts for the current target into dist/ (six-target sweep: ci-local release job; see .github/workflows/release.yml)
	@./scripts/release.sh