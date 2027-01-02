# Changelog

All notable changes to this project are listed in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
with the section names of Conventional Changelog. The project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### ⚠ BREAKING CHANGES

- The module needs ocpp16, ocpp201 and ocpp21 after v0.5.1, v0.8.1 and v0.8.1. A
  store of OCPP 1.6 needs the new method `Transactions` of `store.Transactions`.
  ([#44](https://github.com/evcorehq/ocppcore/pull/44))
- A `SessionStore` must keep the new field `Outgoing.Deadline`. Without it, a CALL
  can go out after its caller gave up.
  ([#46](https://github.com/evcorehq/ocppcore/pull/46))
- `engine.Engine.Send` refuses a new password with `engine.ErrTooManyPasswords`
  when 4 others wait for the answer of the station.
  `registry.Station.ProposeKey` then opens no change.
  ([#46](https://github.com/evcorehq/ocppcore/pull/46))
- `registry.Station.ProposeKey` and `ProposeProfile` take a `registry.Call`: the
  message ID and the Action of the CALL. `registry.KeyChange` and
  `registry.ProfileChange` have the new field `Action`, and a store must keep it.
  A change that an older version stored has none, and still ends with its answer.
  ([#53](https://github.com/evcorehq/ocppcore/pull/53))
- The caller of `engine.Engine.Send` must call `Discard` when Send returns an
  error and the CALL does not go out. Send no longer ends the password that it
  opened: another process can have sent the same CALL, and the station was then
  locked out.
  ([#53](https://github.com/evcorehq/ocppcore/pull/53))
- The module needs ocpp21 with `credentials.Store.AcceptBasicAuthPassword`.
  ([#53](https://github.com/evcorehq/ocppcore/pull/53))

### Features

- `Outgoing.Deadline` and `engine.Message.Deadline` say until when the caller of
  a CALL waits. `Session.CancelLate` takes the CALLs back that did not go out in
  time.
  ([#46](https://github.com/evcorehq/ocppcore/pull/46))
- `registry.Station.CanProposeKey` reports whether the station can take a new
  password.
  ([#46](https://github.com/evcorehq/ocppcore/pull/46))
- `registry.Station.AcceptKey` takes the answer for the password of one slot.
  ([#53](https://github.com/evcorehq/ocppcore/pull/53))

### Bug Fixes

- A station that stored a new password, but whose answer got lost, can always
  connect with it (A01.FR.03). Before, 4 later changes of the password locked it
  out.
  ([#46](https://github.com/evcorehq/ocppcore/pull/46))
- A Session keeps the last 16 answers, not 4. So a station that sends a CALL of
  OCPP 2.0.1 or 2.1 again gets the same answer, also when it sent some others
  after the first one.
  ([#46](https://github.com/evcorehq/ocppcore/pull/46))
- A new password of a network profile ends the older ones of that network profile
  when the station accepts it.
  ([#46](https://github.com/evcorehq/ocppcore/pull/46))
- `engine.Engine.Receive` ignores an answer to a CALL that is still in the
  outbox. Before, such an answer could end the old password, or open a trigger.
  ([#44](https://github.com/evcorehq/ocppcore/pull/44))
- A late answer that breaks the schema, such as `{"status":"Accepted"}` for a
  SetVariables, no longer ends a change of the password (A01.FR.03). Before, a
  station that did not store the new password was locked out.
  ([#44](https://github.com/evcorehq/ocppcore/pull/44))
- `engine.Step.Taken` does not name a CALL of OCPP 2.0.1 or 2.1 that got
  SecurityError. So the CSMS handles the same message again once it accepted the
  station (E13.FR.02), and a repeated wrong serialNumber gives its fault again
  (B01.FR.12).
  ([#44](https://github.com/evcorehq/ocppcore/pull/44))
- The fault for a CALLRESULTERROR no longer has its errorDescription. The
  station writes that text, and it can quote a secret value.
  ([#44](https://github.com/evcorehq/ocppcore/pull/44))
- `registry.Station.ActiveSlot` is empty after a connection without a password.
  Before, a later change of the password could end the one of another network
  profile (B09.FR.27).
  ([#44](https://github.com/evcorehq/ocppcore/pull/44))

- `storetest` checks that two processes cannot both create a station, and that a
  store refuses a repeated message ID with `ErrDuplicateMessageId` or
  `ErrConflict`. A store that breaks these rules now fails its tests.
  ([#47](https://github.com/evcorehq/ocppcore/pull/47))
- A station that refuses the new password of a network profile keeps the one that
  it accepted before (A01.FR.04). Before, that one ended when the station accepted
  a new password for itself in the same SetVariables.
  ([#53](https://github.com/evcorehq/ocppcore/pull/53))
- Accepted passwords of a network profile no longer use up the limit of 4 open
  ones. Before, SetVariables and SetNetworkProfile for that profile failed after
  4 of them.
  ([#53](https://github.com/evcorehq/ocppcore/pull/53))
- A late answer in the form of another Action ends no password and no security
  profile.
  ([#53](https://github.com/evcorehq/ocppcore/pull/53))
- The error for a CALL that breaks several rules names them on one line. Before,
  ocpp showed only the first one to the CSMS.
  ([#53](https://github.com/evcorehq/ocppcore/pull/53))
- `registry.Station.Admit` keeps a password of a network profile that the station
  stored after the one for itself (OCPP 2.1, B09.FR.18 and B09.FR.27). Before,
  a lost answer could end it, and the station was locked out
  ([#55](https://github.com/evcorehq/ocppcore/issues/55)).
  ([#56](https://github.com/evcorehq/ocppcore/pull/56))

### Documentation

- The testing guide names PostgreSQL 16, the oldest version that EVCore supports,
  in place of 19.

## [v0.7.1] - 2027-01-01

### Bug Fixes

- A pending station may send the message of a trigger only after a valid answer
  that accepts it (OCPP 1.6, section 4.2; OCPP 2.0.1 and 2.1, B02.FR.09). An
  answer such as `{"STATUS":"Accepted"}` was enough.
- The end of a trigger is saved before its message is handled, so a fault of the
  store no longer lets a station send the message of one trigger twice.
- The time of a leap second with a fraction no longer comes after a later time.

## [v0.7.0] - 2026-12-31

### ⚠ BREAKING CHANGES

- `engine.Engine.Send` refuses a CALL with a missing or wrong field, and a
  message that the CSMS does not send, with `ErrInvalidCall`. For OCPP 1.6 it
  also checks the connector and the transaction of a charging profile (sections
  3.13.1 and 5.16).
- A `registry.KeyChange` with the zero hash says that a network profile has no
  password any more. A database must store and return it; package `storetest`
  checks that.
- The stores of the versions keep the new type `Instruction` of a station in
  status Pending, with all of its fields. The `storetest` packages of `ocpp16`,
  `ocpp201` and `ocpp21` check that.

### Features

- `engine.Engine.Discard` ends the change of a password or a security profile
  for a CALL that never went out. Before, the CSMS went on taking a password
  that the station never got. It also ends the permission of a trigger that
  never went out.
- `engine.Engine.Read` returns the normal message in a signed CALL or SEND of
  OCPP 2.0.1 and 2.1 ("it SHALL extract the encapsulated normal message", Part
  4, section 7.2). `Frame` stays the signed one. Before, a signed message of the
  station got NotImplemented, and a signed CALL of the CSMS went round the
  rules.

### Bug Fixes

- A late answer to a CALL with a new password ends the change: with Accepted,
  the old password is no longer right (A01.FR.03). Before, both passwords stayed
  right until the station connected again.
- A message that a trigger asked for is taken in status Pending also when the
  CALL went out before the CSMS answered Pending (B02.FR.09).
- A station of OCPP 2.0.1 with more than four network profiles can connect with
  the security profile of each (B10.FR.03).
- A password that two network profiles share no longer ends the old password of
  one of them when its CALL got lost (OCPP 2.1, B09.FR.18).
- The answer to a repeated BootNotification or Heartbeat of OCPP 2.0.1 and 2.1
  has the current time. Before, it had the time of the first answer, and the
  station set its clock by it (G02.FR.03).
- A station of OCPP 2.0.1 that connected with a lower one of two new security
  profiles can still connect with the higher one of another network profile
  (B10.FR.03).
- A station of OCPP 2.1 with the same password in two network profiles keeps
  both after a new password of SecurityCtrlr. Before, the registry could end the
  one that the station still used (B09.FR.18, B09.FR.27).
- A SetNetworkProfile of OCPP 2.1 without a password ends the old password of
  its slot, once the station accepts it (B09.FR.01, B09.FR.16).
- A Charge Point of OCPP 1.6 with the status Pending or Rejected gets
  SecurityError for a message that it may not send (OCPP-J errata v1.0, item
  3.8).
- A station with the status Pending may send a triggered message only after it
  accepted the CALL that asks for it, and only for the same connector or report
  (OCPP 1.6 sections 4.2 and 5.17; OCPP 2.0.1 and 2.1, B02.FR.09 and F06.FR.04).
  An answer after the timeout counts too.
- The rules of the released libraries apply. A dateTime can have a leap second
  (RFC 3339, section 5.7), and one of OCPP 1.6 more than 9 digits in its
  fraction (section 3.15). A GetCompositeSchedule.conf of OCPP 1.6 with a
  `startSchedule` is refused (errata v4.0, item 3.57), and so is a
  PublishFirmwareStatusNotificationRequest with status Published and no location
  (OCPP 2.0.1, Messages, section 1.42.1; OCPP 2.1, section 1.61.1).

### Build System

- Each pull request runs the strictness suite of `ocpp-conformance`: rules of the
  OCPP spec against the real engine, built with the change. `AGENTS.md` says what
  to do when a rule fails.
- CI keeps the Go modules and the compiled code between runs, and skips its jobs
  on `main` when a pull request passed with the same files.
- `govulncheck` runs in the Test job of a pull request. The Security workflow
  runs every Sunday only.
- By default, `make test-fuzz` runs each target for a number of inputs, not for
  a time. With a time, Go can fail when no input failed.

## [v0.6.0] - 2026-12-30

### ⚠ BREAKING CHANGES

- `registry.Station.ProposeKey` and `ProposeProfile` take the slot of the
  network profile after the message ID. Use `""` for the password or the profile
  of the whole station.
- A `registry.Store` keeps the new fields `NetworkKeys` and `ActiveSlot` of a
  `Station`, and `Slot` and `ActiveSlot` of its open changes. An
  `ocppcore.SessionStore` keeps the new field `Sent` of a `Session`. `storetest`
  checks them.
- The caller of `Engine.Receive` calls `Engine.Repeat` for a message that
  `SessionStore.Seen` knows, and tells the callers of `Step.Dropped`.
- `Engine.Send` returns `ErrInvalidCall` for a security profile that is lower
  than the one of the station. The registry refuses a station that connects with
  it (A05.FR.07, and A05.FR.09 of OCPP 1.6).

### Features

- The registry keeps one password for each network profile of OCPP 2.1, next to
  the one of the station (B09.FR.16, B09.FR.18 and B09.FR.27).
- `Engine.Repeat` and `Session.Repeat` send the answer again to a station of
  OCPP 2.0.1 or 2.1 that sends a CALL again with the same message ID (Part 4,
  section 4.1.4).
- `Step.Dropped` holds the queued CALLs that a station may no longer get after
  its BootNotification.
- `MalformedError.AnswerTo` names the CALL of the CSMS that a malformed answer
  belongs to.
- `ErrAlreadyAccepted` reports a TriggerMessage.req for a BootNotification.req
  to a Charge Point that is accepted (OCPP 1.6 errata v4.0, item 3.40).

### Bug Fixes

- A station that got InternalError for a CALL of OCPP 2.0.1 or 2.1 can send it
  again with the same message ID, and the CSMS handles it.
- A CALL that waits in the outbox no longer goes out when the registration
  status changed to one that does not allow it.
- `currentTime` in the answer to a BootNotification and a Heartbeat is the time
  of the answer, not the time when the message arrived.
- A CALL of OCPP 2.0.1 or 2.1 of which only the Payload is malformed gets
  FormatViolation (Part 4, section 4.3).
- `Station.Admit` checks each password once for a request. With open profile
  changes it checked them once for each profile.
- A connection with one new security profile keeps the open change to a higher
  one of another network profile.

### Documentation

- `CONTRIBUTING.md` says when the module path needs the major version, such as
  `/v2`.

### Build System

- `scripts/release.sh` also stops for an untracked file, and removes the local
  tag when a hook or a rule declines it at every push address of origin, so the
  release can run again.
- `make api-diff`, the check for a breaking change in CI and the annotations of
  CI handle a base without a `go.mod`, a long list of commits and a file name
  with a comma.
- CI shows the last diagnostic of a tool also when its output has no line break
  at the end.

## [v0.5.0] - 2026-12-29

### ⚠ BREAKING CHANGES

- `Engine.Send` checks the registration status of a station of OCPP 1.6 too
  (section 4.2). It returns `ErrNotAccepted` for every CALL in status Rejected,
  and for RemoteStartTransaction and RemoteStopTransaction in status Pending.
- `Engine.Send` returns `ErrInvalidCall` for each CALL of OCPP 2.0.1 and 2.1 that
  breaks a rule of the use cases in Part 2, for example a TxProfile without a
  transactionId (K01.FR.03).
- An answer of the Decider that breaks a rule of the spec counts as no answer.

### Bug Fixes

- `Step.Fault` has the error of a Decider that gave no answer, also when the
  station gets the fallback of the spec.
- An older StatusNotification of OCPP 1.6 gives an event too.
- A Pending station of OCPP 2.1 may send the SignCertificateRequest that the CSMS
  asked for with the trigger `SignV2G20Certificate`.

### Build System

- `make test-fuzz` fails when a package does not compile. Before, it left out the
  fuzz targets of that package and passed.
- CI also shows the compile errors of `go vet` at their line in the pull request.

## [v0.4.0] - 2026-12-29

### ⚠ BREAKING CHANGES

- `Config.Decider21` needs the new method `GetCertificateChainStatus` of ocpp21
  (OCPP 2.1, use case M07).

### Features

- A station of OCPP 2.1 gets an answer to GetCertificateChainStatus. It got
  CALLERROR NotSupported.

### Bug Fixes

- A StopTransaction of OCPP 1.6 with a transaction id that the store does not
  have, such as -1 (errata v4.0, item 3.18), saves a `transaction.Stopped`
  event.
- A start by button gets status Accepted when the Decider gives no answer
  (OCPP 2.0.1 and 2.1, C02.FR.02). The other fields of an answer without
  `idTokenInfo`, such as `transactionLimit`, still go to the Charging Station.

### Build System

- On macOS too, `make test-coverage` fails when a test fails, and
  `make test-bench` when a benchmark fails.

## [v0.3.0] - 2026-12-29

### ⚠ BREAKING CHANGES

- `Engine.Send` refuses a ClearChargingProfileRequest of OCPP 2.0.1 or 2.1 that
  breaks a rule of the CSMS, with `engine.ErrInvalidCall` (Part 2, K10.FR.02; in
  OCPP 2.1 also K10.FR.06). The rules are in ocpp201 and ocpp21.

### Build System

- `scripts/release.sh` stops when the Full tests workflow did not pass for the
  files that it releases.

## [v0.2.2] - 2026-12-28

### Bug Fixes

- `registry`: `Admit` ignores a stored change to a lower security profile. A
  database of v0.2.0 or earlier can hold one, and with profile 0 it still let
  anyone connect as that station of OCPP 1.6 without a password.

### Build System

- The workflow Weekly is now Full tests, and Weekly Security is now Security.

## [v0.2.1] - 2026-12-28

### Bug Fixes

- `registry`: a CALL with a lower security profile no longer opens a change. A
  CSMS that sent `SecurityProfile` 0 to a station of OCPP 1.6 let anyone connect
  as that station, without a password, until the station answered.
- `registry`: a CALL that opens its change again keeps its place among the open
  changes. It went to the end, and the answer to it then ended the change after
  it.
- `engine`: a CALL of OCPP 2.1 with a new password and security profile 3 leaves
  no open change of the password when `Send` refuses the profile.
- `engine`: `Read` copies the frame, so the caller can use its buffer again.
- `storetest`: a store may give back an empty list in place of a nil one.

## [v0.2.0] - 2026-12-28

### ⚠ BREAKING CHANGES

- `SessionStore.Save` returns the Session with its new `Revision`, and
  `ErrConflict` when the stored session changed since the caller loaded it. So a
  process that lost its hold on a station never undoes the work of another one.
  A store never gives the same `Revision` to a station again, also not after
  `Delete`.
- `Session.Enqueue` takes an `Outgoing`. Its new field `Caller` names who waits
  for the answer. The session keeps it with the CALL, and gives it back in the
  `PendingCall`. A store must keep it too.
- `Session.CheckConnection` and `ErrStaleConnection` are gone. Which connection
  of a station counts is not a rule of OCPP. Compare `Session.ConnectionId`.

### Features

- Add package `engine`: one `Engine` that serves OCPP 1.6, 2.0.1 and 2.1. It
  answers each message of a station, applies the rules for a CALL of the CSMS,
  and follows the changes of passwords and security profiles. It needs no
  database: the caller gives it the stores.
- Add package `registry`, from evcorehq/ocpp: the password and the security
  profile of each station, and who may connect.
- Each package has a README, and more examples run in the documentation.
- Add package `storetest`: the checks for the stores that a team writes for its
  own database.

### Build System

- CI and the Weekly workflow run the tests on the latest stable Go only. The
  other CI jobs still compile the module with the minimum version in `go.mod`.
- CI runs the short checks in one job. The Weekly workflow runs on Sundays and on
  `release/` branches, not on each merge to `main`. The Dependency Review
  workflow is removed; `govulncheck` still checks each pull request.

## [v0.1.1] - 2026-12-28

### Build System

- A release tag must have a signature of the maintainer again.
- `scripts/annotate-go-diagnostics.sh` also works with bash 3.2, the version of
  macOS. Its tests failed there, so `scripts/release.sh` stopped before the tag.
- Dependabot looks for new versions on the first day of every other month, at
  00:00 UTC, and no longer every Monday.

### Documentation

- The links use `ocppws` and `ocppgateway`, the new names of the repositories
  `ocppj-ws` and `ocpp-gateway`.

## [v0.1.0] - 2026-12-26

The first release. The API can change in any version before v1.0.0.

### ⚠ BREAKING CHANGES

- `Session.Flush` keeps every answer in the outbox and returns it again at
  each call. Pass the frames you wrote to the new `Session.Written` and save
  the Session, or the answers go out again. A process that stops between the
  save and the write no longer loses the answer to a CALL of the station.
- `Session.Begin`, `Session.Pending`, `ErrCallInFlight` and
  `ErrInvalidDirection` are gone. `Session.Resolve` takes only the message
  ID: it ends the CALL of the CSMS. `Session.FromStation` is a list.

### Features

- Add `Session.Cancel`, which takes back a queued CALL of the CSMS that
  nobody waits for any more, so the station never acts on it.
- Add an ordered queue and an outbox to `Session`. `Enqueue` queues a CALL
  of the CSMS, and `Flush` sends it once no other CALL of the CSMS is in
  flight (OCPP-J section 4.1.1). `Flush` sends every answer at once, so a
  CALLRESULT reaches the wire before any CALL of the CSMS that follows it.
- Add `Session.Receive` and `Session.Answer` for the CALLs of the station.
  `Receive` takes a second CALL while the first is pending, and the CSMS
  answers both: section 4.1.1 binds the sender and gives the receiver no
  rule.
- Add `Session.Deadline`: when the next pending CALL times out. `Expire`
  drops the CALLs of both directions that timed out.
- Newest connection wins (engine ADR 0013): add `Session.CheckConnection`
  and `ErrStaleConnection`, to drop late messages of a replaced
  connection, and `Session.Unanswered`, the CALLs of the CSMS to report as
  failed. The newest connection is the latest Connect in the station's
  message order, never the later `ConnectedAt` (engine ADR 0030 section
  4), so `SessionStore.Save` does not compare times. `MemoryStore`
  compares identities without regard to case (engine ADR 0027).
- Add `Session`, `PendingCall` and `Direction`: one pending CALL per
  direction (OCPP-J section 4.1.1), with `Resolve` and `Expire`.
- Add `ResponseTimeout` (30 s), the default timeout, with its spec source,
  and `Session.Timeout` for the timeout a station is configured with.
- Add the `SessionStore` port and `MemoryStore`, so the session state lives
  outside the process. `Save` records the message ID of a CALL in the same
  atomic step, so a message delivered twice is applied once (section 4.1.4).

### Build System

- A release tag needs no signature for now.
- Add bats tests of the release scripts (`scripts/*.bats`, from the shared
  template), the `make test-scripts` target and the CI job "Script tests",
  which the required checks now include.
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
