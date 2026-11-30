# 0001. Tooling and repository conventions

- Status: Accepted
- Date: 2026-11-30

## Context

Cairn needs reproducible builds, lint and CI from the first commit, at no cost.
The tooling should be simple to explain and identical on every machine.

## Decision

1. **The engine module has zero dependencies.** It uses only the standard
   library. A storage engine is trusted with data, so every dependency is
   code we would have to audit. Exceptions need their own ADR.
2. **Dev tools live in a separate module, `tools/go.mod`,** registered with Go
   1.24+ `tool` directives and run as `go tool -modfile=tools/go.mod <tool>`.
   Versions are pinned and checksummed in `tools/go.sum`. The engine's
   `go.mod` stays clean, so users who import Cairn never inherit tool
   dependencies.
3. **The Go version floor is the oldest supported Go release** (`go 1.26.0`).
   CI tests the two supported releases (`stable`, `oldstable`).
4. **CI only calls Makefile targets.** The same command produces the same
   result locally and in CI, and `make check` runs every gate.
5. **Linux and macOS are tested in CI.** Their fsync semantics differ, and
   Windows is not supported.
6. **golangci-lint v2**, starting from its standard set plus linters that find
   bugs in storage code. Each one is justified inline in `.golangci.yml`.
7. **Decisions are recorded as ADRs** in `docs/adr/`.

## Alternatives considered

- **`tool` directives in the main `go.mod`:** simpler, but tool dependencies
  would appear in the module graph of every project that imports Cairn.
- **Installing tools globally (`brew`, `go install`):** versions drift between
  machines and CI.
- **The `golangci-lint-action` in CI:** faster cold starts, but it pins the
  version separately from local runs. Building from `tools/go.mod` (cached by
  `setup-go`) keeps a single source of truth.

## Consequences

- The first `make lint` compiles golangci-lint (about 20 seconds); after that
  it is cached.
- Dependabot keeps `tools/go.mod` and the GitHub Actions versions current.
- Adding a dependency to the engine is a deliberate, recorded decision.
- All tools in one module share one version of each dependency (Go's
  minimal version selection). Tools that need incompatible versions cannot
  coexist. actionlint was dropped for this reason: it and golangci-lint need
  conflicting versions of a YAML library. Run it ad hoc with
  `go run github.com/rhysd/actionlint/cmd/actionlint@latest`.
