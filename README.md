# ocppcore

[![CI](https://github.com/evcorehq/ocppcore/actions/workflows/ci.yml/badge.svg)](https://github.com/evcorehq/ocppcore/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/evcorehq/ocppcore.svg)](https://pkg.go.dev/github.com/evcorehq/ocppcore)
[![Go version](https://img.shields.io/github/go-mod/go-version/evcorehq/ocppcore?logo=go)](#requirements)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

`ocppcore` holds the OCPP-J session mechanics that every OCPP version
shares: pending CALLs, the order of frames on the wire, timeouts and
message IDs.

> **Status:** in development, before v1.0.0. The API can change in any
> commit. Other repositories pin this module by commit until v1.0.0.
> [CHANGELOG.md](CHANGELOG.md) lists each change.

## Overview

`ocppcore` keeps the rules of OCPP-J that hold for every OCPP version: one
CALL in flight per direction on each connection, the timeout of a CALL, and
message IDs that a sender never uses twice on one connection (OCPP-J 1.6,
OCPP 2.0.1 and OCPP 2.1 Part 4, section 4.1). It also knows the two message
types that OCPP 2.1 adds: SEND, which needs no answer, and CALLRESULTERROR.

It knows no OCPP message name and parses no JSON. The caller parses each
message with the OCPP-J library of its version and tells `ocppcore` what it
saw. `ocppcore` holds no state in memory: the session state sits behind a
store port, so any process can serve any station. It imports only the
standard library.

| It does | It never does, and where that lives |
| --- | --- |
| Track the pending CALL of each direction | Parse or write OCPP-J messages: [ocpp16j](https://github.com/evcorehq/ocpp16j), [ocpp201j](https://github.com/evcorehq/ocpp201j), [ocpp21j](https://github.com/evcorehq/ocpp21j) |
| Time out a CALL that gets no answer | Hold the WebSocket: [ocppj-ws](https://github.com/evcorehq/ocppj-ws) |
| Queue a CALL of the CSMS while one is in flight, and send answers before later CALLs | Know an OCPP message name or its rules: the version engines [ocpp16](https://github.com/evcorehq/ocpp16), [ocpp201](https://github.com/evcorehq/ocpp201), [ocpp21](https://github.com/evcorehq/ocpp21) |
| Spot a message ID used twice, so a message delivered twice is applied once | Store sessions in a database: the store adapter of the engine |
| Let the newest connection of a station win | Decide whether a station may connect: the core, [evcorehq/ocpp](https://github.com/evcorehq/ocpp) |

`ocppcore` is one piece of the evcore OCPP engine. Every piece can be used
alone, by any project.

## Requirements

- Go 1.26 or later.

## Install

```sh
go get github.com/evcorehq/ocppcore
```

## Usage

A `Session` is a value. Load it from a `SessionStore`, apply one message,
flush the outbox and save the result. Then write the frames that `Flush`
returned to the wire, in order, pass them to `Written` and save again.

- `Enqueue` puts a CALL of the CSMS in the outbox. `Flush` sends it only
  when no other CALL of the CSMS is in flight, so the CSMS keeps one CALL in
  flight and queued CALLs go out in order.
- `Resolve` ends the CALL of the CSMS that the station's CALLRESULT or
  CALLERROR answers.
- `Receive` records a CALL of the station, also while another one is
  pending: the spec binds the sender, not the receiver.
- `Answer` ends a CALL of the station and puts its CALLRESULT or CALLERROR
  in the outbox. `Flush` sends an answer at once, before any CALL added
  after it.
- `Written` drops the answers that you wrote to the wire. Until then every
  `Flush` returns them again, so a crash between the save and the write
  loses no answer. A CALL of the CSMS goes out at most once.
- `Cancel` takes back a queued CALL that nobody waits for any more. A CALL
  on the wire cannot be taken back.
- `Expire` drops the CALLs that timed out; call it first. `Deadline` says
  when the next CALL times out. No method reads the clock.
- Newest connection wins: save an empty `Session` for the new connection,
  close the old one and report each CALL of `Unanswered` as failed.
  `CheckConnection` drops what the old connection still sends. The newest
  connection is the latest Connect in message order, not the latest time.
  Identities ignore case.

```go
now := time.Now()
session := ocppcore.Session{
    Identity:     "CS001",
    ConnectionId: "conn-1",
    Subprotocol:  "ocpp1.6",
    ConnectedAt:  now,
    Timeout:      ocppcore.ResponseTimeout,
}

session, _ = session.Enqueue("19223201", "Reset", soft) // soft, hard: frames
session, _ = session.Enqueue("19223202", "Reset", hard)

session, sent := session.Flush(now)
// sent holds the first CALL only. The second waits in session.Outbox.

// The CALLRESULT carries the same message ID and no Action.
session, call, err := session.Resolve("19223201")
// call.Action == "Reset", err == nil

session, sent = session.Flush(now)
// sent holds the second CALL.
```

| Name | What it is |
| --- | --- |
| `Session` | The state of one station connection: identity, connection, subprotocol, the pending CALLs of each direction and the outbox |
| `PendingCall` | A CALL that has not been answered and has not timed out |
| `Outgoing` | A frame in the outbox: a CALL of the CSMS, or the answer to a CALL of the station |
| `Direction` | `CSMSToStation` or `StationToCSMS`, the sender of a message ID |
| `ResponseTimeout` | The default timeout, 30 s, with its spec source in the godoc. `Session.Timeout` sets the timeout the station is configured with |
| `SessionStore` | Port: load, save and delete the session of a station. `Save` also records the message ID of the CALL in the same atomic step, so a CALL delivered twice is applied once |
| `MemoryStore` | The store in memory, for tests and one-process programs |

## Dependencies

The standard library comes first. This module uses only these outside
modules:

| Module | Why |
| --- | --- |
| None | `ocppcore` uses the standard library only. |

## Documentation

- [pkg.go.dev](https://pkg.go.dev/github.com/evcorehq/ocppcore): the API
  reference and the runnable examples.
- [docs/](docs/README.md): design notes and architecture decision records.
- [docs/testing.md](docs/testing.md): the testing policy: the test
  levels, what a change owes, and how to run each level.
- [AGENTS.md](AGENTS.md): the commands and rules for people and coding
  agents who change this repository.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). By opening a pull request you accept
the [Contributor License Agreement](CLA.md).

## License

[MIT](LICENSE), copyright Alexis Sánchez.
