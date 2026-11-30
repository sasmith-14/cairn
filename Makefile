# Cairn developer workflow. Run `make` to list targets.
#
# CI runs these same targets, so "passes locally" means "passes in CI".
# Dev tools (golangci-lint, govulncheck, benchstat) are pinned in tools/go.mod
# and run with `go tool`, so there is nothing to install globally and every
# machine uses the same versions.

GO       ?= go
TOOL     := $(GO) tool -modfile=tools/go.mod
PKGS     := ./...

# Overridable knobs, e.g. `make bench BENCH=Get COUNT=5` or `make fuzz FUZZTIME=5m`.
BENCH         ?= .
COUNT         ?= 10
FUZZTIME      ?= 30s
STRESS_TIME   ?= 60s
LAZYFS_TIME   ?= 60s
COMPARE_FLAGS ?= -num 1000000
BENCHDIR      := .bench

.DEFAULT_GOAL := help

.PHONY: help
help: ## List targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

## ---- Build and test ---------------------------------------------------------

.PHONY: build
build: ## Compile all packages and build the binaries into bin/
	$(GO) build $(PKGS)
	$(GO) build -o bin/ ./cmd/...

.PHONY: test
test: ## Run tests in random order, bypassing the test cache
	$(GO) test -shuffle=on -count=1 $(PKGS)

.PHONY: race
race: ## Run tests under the race detector
	$(GO) test -race -shuffle=on -count=1 $(PKGS)

.PHONY: cover
cover: ## Run race-enabled tests with coverage; writes coverage.out
	$(GO) test -race -shuffle=on -count=1 -covermode=atomic -coverprofile=coverage.out $(PKGS)
	@$(GO) tool cover -func=coverage.out | tail -n 1

.PHONY: cover-html
cover-html: cover ## Open the coverage report in a browser
	$(GO) tool cover -html=coverage.out

.PHONY: fuzz
fuzz: ## Run every fuzz target for FUZZTIME each (go test runs one target at a time)
	@set -e; for pkg in $$($(GO) list $(PKGS)); do \
		for target in $$($(GO) test -list '^Fuzz' $$pkg | grep '^Fuzz' || true); do \
			echo "==> $$pkg $$target ($(FUZZTIME))"; \
			$(GO) test -run='^$$' -fuzz="^$$target$$" -fuzztime=$(FUZZTIME) $$pkg; \
		done; \
	done

.PHONY: stress
stress: ## Real-process kill -9 crash test for STRESS_TIME
	$(GO) run ./cmd/cairn-stress -duration $(STRESS_TIME)

.PHONY: lazyfs
lazyfs: ## Power-loss crash test on LazyFS (Linux only) for LAZYFS_TIME
	DURATION=$(LAZYFS_TIME) ./scripts/lazyfs-stress.sh

.PHONY: mutation
mutation: ## Plant durability bugs one at a time and require the tests to catch each
	./scripts/mutation-test.sh

## ---- Benchmarks -------------------------------------------------------------

.PHONY: bench
bench: ## Run benchmarks COUNT times into .bench/new.txt
	@mkdir -p $(BENCHDIR)
	$(GO) test -run='^$$' -bench='$(BENCH)' -benchmem -count=$(COUNT) $(PKGS) | tee $(BENCHDIR)/new.txt

.PHONY: bench-smoke
bench-smoke: ## Run every Go benchmark once, to keep them compiling and working
	$(GO) test -run='^$$' -bench=. -benchtime=1x $(PKGS)

.PHONY: compare
compare: ## Benchmark Cairn against Pebble, goleveldb, Badger and bbolt (COMPARE_FLAGS)
	cd bench/compare && $(GO) run . $(COMPARE_FLAGS)

.PHONY: bench-baseline
bench-baseline: ## Save .bench/new.txt as the baseline (.bench/old.txt)
	cp $(BENCHDIR)/new.txt $(BENCHDIR)/old.txt

.PHONY: bench-compare
bench-compare: ## Compare baseline and new results with benchstat
	$(TOOL) benchstat $(BENCHDIR)/old.txt $(BENCHDIR)/new.txt

## ---- Quality gates ----------------------------------------------------------

.PHONY: fmt
fmt: ## Format code (gofumpt + goimports)
	$(TOOL) golangci-lint fmt

.PHONY: lint
lint: ## Run golangci-lint (includes go vet and format checks)
	$(TOOL) golangci-lint run

.PHONY: vuln
vuln: ## Scan for known vulnerabilities in dependencies and the Go toolchain
	$(TOOL) govulncheck $(PKGS)

MODULES := . tools bench/compare

.PHONY: tidy
tidy: ## Tidy go.mod/go.sum in every module
	@for m in $(MODULES); do (cd $$m && $(GO) mod tidy) || exit 1; done

.PHONY: tidy-check
tidy-check: ## Fail if any go.mod/go.sum is not tidy
	@for m in $(MODULES); do echo "tidy-check $$m"; (cd $$m && $(GO) mod tidy -diff) || exit 1; done

.PHONY: tools
tools: ## Pre-build the pinned dev tools (optional; `go tool` builds on first use)
	$(GO) build -modfile=tools/go.mod -o /dev/null tool

.PHONY: check
check: tidy-check lint race vuln ## Run every CI gate locally: do this before pushing

.PHONY: clean
clean: ## Remove binaries, coverage and benchmark output
	rm -rf bin coverage.out $(BENCHDIR)
