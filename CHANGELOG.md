# Changelog

All notable changes to this project are listed in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
with the section names of Conventional Changelog. The project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Features

- Add `Session`, `PendingCall` and `Direction`: one pending CALL per
  direction (OCPP-J section 4.1.1), with `Begin`, `Resolve` and `Expire`.
- Add `ResponseTimeout` (30 s), the default timeout, with its spec source,
  and `Session.Timeout` for the timeout a station is configured with.
- Add the `SessionStore` port and `MemoryStore`, so the session state lives
  outside the process. `Save` records the message ID of a CALL in the same
  atomic step, so a message delivered twice is applied once (section 4.1.4).

### Build System

- Adopt the testing policy in [docs/testing.md](docs/testing.md): each test
  file has one level (unit, functional, integration or end-to-end) set by
  its name and build constraint. CI runs every level once under `-race`,
  holds each package to 90% coverage and checks the level of each test file.
  New `make` targets: `check`, `test-unit`, `test-functional`,
  `test-integration`, `test-coverage-html`, `lint-levels`. `make test-all`,
  `make test-postgres`, the `postgres` CI job and the `race`, `fuzz`,
  `bench` and `postgres` build tags are gone. Add a race test of one message
  key saved by many goroutines at once.
  ([#6](https://github.com/evcorehq/ocppcore/pull/6))
- Add the shared tooling of the evcore Go repositories: CI (lint, tests with
  the race detector, API diff), Makefile, release script, docs layout,
  AGENTS.md and the license files.
- Restore the Dependency Review workflow: it checks the dependencies a pull
  request adds or changes, now that the dependency graph is on.
- Rename the PostgreSQL test setting `DATABASE_URL` to
  `OCPP_DATABASE_URL` in the Makefile and CI, the name the other evcore
  repositories use.

### Documentation

- State the job of `ocppcore` in the README, AGENTS.md and the package
  comment: the OCPP-J session mechanics that every version shares, and what
  belongs to other pieces.
