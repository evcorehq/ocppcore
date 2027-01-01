# AGENTS.md

This file is for people and coding agents who change `ocppcore`. It lists
the tools you need, the commands to run and the rules of the project.
[CONTRIBUTING.md](CONTRIBUTING.md) explains the pull request process.

## What this repository is

`ocppcore` is the OCPP logic of a CSMS, without a database. Any team can take
it and connect it to its own database.

What belongs here: every rule of the OCPP spec that more than one version has.

| Package | What it holds |
| --- | --- |
| `ocppcore` | The session: the rules of OCPP-J section 4.1. One CALL in flight per direction per connection (4.1.1), the timeout of a CALL (4.1.1), message IDs, remembered per sender and connection (4.1.4). It parses no message and never names an Action |
| `engine` | One engine that serves OCPP 1.6, 2.0.1 and 2.1, and the rules that the versions share |
| `registry` | The password and the security profile of each station, and who may connect |
| `storetest` | The checks for the stores of a database |

What belongs elsewhere:

- The JSON form of OCPP-J messages, the message ID length and the error
  codes belong to [ocpp16j](https://github.com/evcorehq/ocpp16j),
  [ocpp201j](https://github.com/evcorehq/ocpp201j) and
  [ocpp21j](https://github.com/evcorehq/ocpp21j).
- A rule that only one version has belongs to its version engine:
  [ocpp16](https://github.com/evcorehq/ocpp16),
  [ocpp201](https://github.com/evcorehq/ocpp201) or
  [ocpp21](https://github.com/evcorehq/ocpp21).
- What the OCPP spec does not ask for belongs to
  [ocpp](https://github.com/evcorehq/ocpp): connections, locks, the gateway,
  the APIs, operators and the database.

No package opens a database or a network connection. The linter refuses an
import of `database/sql`. The stores are ports (interfaces), with an in-memory
version. The packages keep no state in memory, and no package-level variables
other than their errors and zero values.

## Terminology

The code uses the words of the OCPP spec. Reading the code should feel like
reading the spec.

| Spec term | Meaning |
| --- | --- |
| CALL, CALLRESULT, CALLERROR | Message types 2, 3 and 4 (section 4.1.3) |
| CALLRESULTERROR, SEND | Message types 5 and 6, OCPP 2.1 only (Part 4, 4.2.3 and 4.2.4) |
| Message ID (MessageId, UniqueId in 1.6) | The string that matches a CALLRESULT or CALLERROR to its CALL (section 4.1.4) |
| Action | The OCPP message name in a CALL or SEND. The session keeps it, never reads it |
| Pending CALL | A CALL that "has not been responded to" and has not "timed out" (section 4.1.1) |
| Station identity | The last segment of the WebSocket URL path (section 3.1.1) |
| Charging Station, CSMS | The two parties. In OCPP 1.6: Charge Point and Central System |

## Prerequisites

- Go 1.26 or later (the minimum in `go.mod`).
- `make` and `git`.
- For `make lint`: [golangci-lint](https://golangci-lint.run/) v2.15.0, the
  version CI pins. It runs staticcheck, so staticcheck needs no install of
  its own.
- For `make lint-md`: [Node.js](https://nodejs.org/), for `npx`. The target
  runs markdownlint-cli at the version that CI pins.
- For `make format`: [gci](https://github.com/daixiang0/gci),
  [gofumpt](https://github.com/mvdan/gofumpt),
  [golines](https://github.com/segmentio/golines) and
  [ripgrep](https://github.com/BurntSushi/ripgrep) (`rg`).
- For `make test-integration` and `make test-coverage`: Docker. The
  integration tests start PostgreSQL 16 with Testcontainers
  (docs/testing.md section 5).

`make api-diff`, `make release-check`, `make test-coverage` and
`make lint-levels` download their tools with `go run`.

## Commands

The `Makefile` is the same in every Go repository of the engine.

| Command | What it does |
| --- | --- |
| `make build` | Compile every package, and every command under `./cmd` into `bin/` |
| `make test` | Coverage run of every level, then the fuzzers |
| `make check` | Lint, unit, functional and integration tests, and build: what CI checks |
| `make test-unit` | Unit tests only (`*_test.go`, `-tags=unit`) |
| `make test-functional` | Functional tests only (`*_functional_test.go`, `-tags=functional`) |
| `make test-integration` | Integration tests only (`*_integration_test.go`, `-tags=integration`), on PostgreSQL 16 in Docker |
| `make test-race` | Every level with the race detector |
| `make test-coverage` | Every level under `-race`, each package held to its floor (90%, `cmd/*` 50%) |
| `make test-coverage-html` | The coverage report, in `reports/coverage.html` |
| `make test-example` | The `Example` functions |
| `make test-fuzz` | Each fuzz target for `FUZZ_TIME` (default `100000x`, inputs) |
| `make test-bench` | Benchmarks, saved to `reports/bench.txt` |
| `make test-scripts` | The bats tests of the shell scripts (`scripts/*.bats`). Needs bats 1.13.0 |
| `make lint` | golangci-lint, go vet (also with `GOARCH=386`) and the test-levels check. It fails on any finding |
| `make lint-levels` | The test-levels check alone (docs/testing.md section 4) |
| `make lint-md` | markdownlint on every Markdown file. It fails on any finding |
| `make format` | Format the code |
| `make api-diff` | Exported API changes compared with `origin/main` |
| `make release-check` | Exported API changes since the latest release, and the suggested next version |

## Rules

- **Stable rules are locked.** The check "Engine / Strictness" runs the rules of
  the OCPP spec in `strict/` of `ocpp-conformance` against the engine with this
  change. When a rule fails, correct the code. Never edit, skip or delete a
  stable rule, never change `strict/stable.lock`, and never run
  `scripts/strict.sh sign` or `remove`. If the rule looks wrong, stop and show
  the maintainer the text of the spec
  ([strict.md](https://github.com/evcorehq/ocpp-conformance/blob/main/docs/strict.md)).
- **Tests follow [docs/testing.md](docs/testing.md).** Each test file has
  one level, set by its name and build constraint; a change adds the tests
  its section 3 asks for.
- **Spec first.** Every OCPP rule cites its section, table, requirement id
  or errata item. When the code and the spec differ, the spec wins. The spec
  source is the repository `aasanchez/ocpp.md` (`OCPP16.md`, `OCPP201.md`,
  `OCPP21.md`).
- **Tie-breaker.** When the spec is not conclusive, follow EVerest
  (libocpp) and cite it.
- **Standard library first.** An outside module comes in only when the plan
  lists it. Add it to `depguard` in `golangci.yml` and to the "Dependencies"
  table of the README, with its reason. Logging is `log/slog`. Tests use
  `testing` only: no testify.
- **One way imports.** Pieces import from the low pieces up to the two
  programs. No piece imports `ocpp-gateway` or `evcorehq/ocpp`.
- **Domain code is pure.** Domain packages import only the OCPP primitive
  libraries. They know no SQL, no gRPC, no queue and no websocket. Stores,
  queues and APIs are ports, with adapters in their own sub-packages.
- **Report, do not decide.** A library returns errors. It never panics, logs
  or exits. Only a `main` package under `./cmd` logs and exits.
- **Minimal API.** Export only what a caller needs. Weigh every new exported
  name.
- **Definition of done.** A change updates the tests, examples, godoc,
  `doc.go`, README and a line under `Unreleased` in `CHANGELOG.md`, in the
  same pull request.
- **Open points.** When the plan leaves a point open that changes an API,
  stored data or a certification result, write your reading as "Proposal"
  in the ADR or pull request. Do not settle it alone.
- **Generated code.** Files from sqlc or buf are generated: change the
  `.sql` or `.proto` source and generate them again. Do not edit them by
  hand. golangci-lint skips them.
- **Branches** follow [Conventional Branch](https://conventionalbranch.org/):
  `feature/`, `bugfix/`, `hotfix/`, `release/` or `chore/`, then a short
  description in lower case with hyphens.
- **Commits** follow [Conventional Commits](https://www.conventionalcommits.org/).
  Mark a breaking change with `type!:` or a `BREAKING CHANGE:` footer.
- **No AI attribution** in commits, pull requests, issues, reviews or code
  comments.
- **Every package folder has a `README.md`.** It says what the package is for,
  how to use it, how it works and which file holds what. The godoc is the
  reference: the README links to it and does not repeat it. Each exported type
  that a caller starts from has a runnable `Example`.
- **Plain language** (ISO 24495-1) in docs, godoc and error text: lead with
  the point, short sentences, active voice.
