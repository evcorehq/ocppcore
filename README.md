# ocppcore

[![CI](https://github.com/evcorehq/ocppcore/actions/workflows/ci.yml/badge.svg)](https://github.com/evcorehq/ocppcore/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/evcorehq/ocppcore.svg)](https://pkg.go.dev/github.com/evcorehq/ocppcore)
[![Go version](https://img.shields.io/github/go-mod/go-version/evcorehq/ocppcore?logo=go)](#requirements)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

`ocppcore` is the OCPP logic of a CSMS, without a database: OCPP 1.6, 2.0.1 and
2.1 behind one engine. Connect it to your own database and your own network.

> **Status:** in development, before v1.0.0. The API can change in any
> version, so pin the one that you use.
> [CHANGELOG.md](CHANGELOG.md) lists each change.

## Overview

`ocppcore` holds the rules of the OCPP spec that a CSMS needs. It joins the
engines of the three versions ([ocpp16](https://github.com/evcorehq/ocpp16),
[ocpp201](https://github.com/evcorehq/ocpp201) and
[ocpp21](https://github.com/evcorehq/ocpp21)) and adds what they share. It opens
no database and no network connection, and holds no state in memory: the state
sits behind store ports that you implement.

| Package | What it holds |
| --- | --- |
| [`engine`](engine) | One `Engine` for the three versions. It answers each message of a station, and applies the rules for a CALL of the CSMS |
| [`registry`](registry) | The password and the security profile of each station, and who may connect |
| `ocppcore` (this folder) | The session of a station: one CALL in flight, timeouts, message IDs and the order of the frames |
| [`storetest`](storetest) | The checks for the stores that you write |

| It does | It never does, and where that lives |
| --- | --- |
| Parse, check and answer each message of a station | Hold the WebSocket: [ocppws](https://github.com/evcorehq/ocppws) |
| Queue a CALL of the CSMS while one is in flight, and time out one without an answer | Lock a station, or run its connections: the engine program, [evcorehq/ocpp](https://github.com/evcorehq/ocpp) |
| Follow each change of a password or security profile, also when an answer is lost | Keep them in a database: your stores, or those of evcorehq/ocpp |
| Ask a `Decider` for each business answer, and use the fallback of the spec without one | Decide who may charge: your CSMS |

## Requirements

- Go 1.26 or later.

## Install

```sh
go get github.com/evcorehq/ocppcore
```

## Usage

### Connect your database

Write a store for each port, and check it in its tests:

| Port | What it keeps | Check | In memory |
| --- | --- | --- | --- |
| `ocppcore.SessionStore` | The session of each connected station | `storetest.Sessions` | `ocppcore.MemoryStore` |
| `registry.Store` | The stations and their credentials | `storetest.Stations` | `registry.Memory` |
| `dispatch.Store` of ocpp16 | Charge Points, transactions and events | `storetest.Store16` | `memstore` of ocpp16 |
| `store.Store` of ocpp201 | Charging Stations, transactions, reports and events | `storetest.Store201` | `memstore` of ocpp201 |
| `store.Store` of ocpp21 | Charging Stations, transactions, reports and events | `storetest.Store21` | `memstore` of ocpp21 |

```go
func TestSessions(t *testing.T) {
    storetest.Sessions(t, func(t *testing.T) ocppcore.SessionStore {
        return mydb.NewSessions(emptyDatabase(t))
    })
}
```

### Handle a message

Leave out the stores of the versions that you do not serve.

```go
csms := engine.New(engine.Config{
    Stations: stations,
    Store16:  store16,
    Store21:  store21,
})

arrived := time.Now() // when the frame came in, before the parsing
message, err := csms.Read(session.Subprotocol, frame)
// ...
session, expired := session.Expire(arrived)
step, err := csms.Receive(ctx, session, message, arrived)
// ...
session, late := step.Session.CancelLate(time.Now())
session, frames := session.Flush(time.Now())
session, err = sessions.Save(ctx, session, step.Taken...)
// write the frames to the station, then:
session, err = sessions.Save(ctx, session.Written(frames))
// call csms.Discard for each late and each dropped CALL, which never went out,
// and tell the callers of the expired, the late and the dropped CALLs
```

The [runnable example](engine/example_functional_test.go) is a small CSMS
without a database. The package documentation of
[`engine`](https://pkg.go.dev/github.com/evcorehq/ocppcore/engine) lists the
steps, with what to do for a malformed frame and for a message that comes twice.

### The session alone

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
- `Repeat` puts a written answer in the outbox again. A station of OCPP 2.0.1 or
  2.1 may send a CALL again with the same message ID when the answer was late.
- `Cancel` takes back a queued CALL that nobody waits for any more. A CALL
  on the wire cannot be taken back.
- `CancelLate` takes back the queued CALLs whose `Deadline` has passed. Call it
  just before `Flush`, which does not look at that deadline. Save the `Session`
  before you tell the callers.
- `Expire` drops the CALLs that timed out; call it first. `Deadline` says
  when the next CALL times out. No method reads the clock.
- `Save` returns the `Session` with a new `Revision`, and refuses one that
  changed since you loaded it, with `ErrConflict`. For a new connection of a
  station, save an empty `Session` with the `Revision` of the old one, and
  report each CALL of `Unanswered` as failed. Identities ignore case.

```go
now := time.Now()
session := ocppcore.Session{
    Identity:     "CS001",
    ConnectionId: "conn-1",
    Subprotocol:  "ocpp1.6",
    ConnectedAt:  now,
    Timeout:      ocppcore.ResponseTimeout,
}

// soft and hard are frames.
session, _ = session.Enqueue(ocppcore.Outgoing{
    MessageId: "19223201", Action: "Reset", Frame: soft,
})
session, _ = session.Enqueue(ocppcore.Outgoing{
    MessageId: "19223202", Action: "Reset", Frame: hard,
})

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
| [ocpp16](https://github.com/evcorehq/ocpp16), [ocpp201](https://github.com/evcorehq/ocpp201), [ocpp21](https://github.com/evcorehq/ocpp21) | The rules of each OCPP version |
| [ocpp16j](https://github.com/evcorehq/ocpp16j), [ocpp201j](https://github.com/evcorehq/ocpp201j), [ocpp21j](https://github.com/evcorehq/ocpp21j) | Parse and write OCPP-J messages |
| [ocpp16messages](https://github.com/evcorehq/ocpp16messages), [ocpp16types](https://github.com/evcorehq/ocpp16types), [ocpp201messages](https://github.com/evcorehq/ocpp201messages), [ocpp21messages](https://github.com/evcorehq/ocpp21messages) | The OCPP messages |
| [ocppsecurity](https://github.com/evcorehq/ocppsecurity) | Passwords, security profiles and certificates |

All of them are pieces of the evcore engine, and none has a database.

## Documentation

- [pkg.go.dev](https://pkg.go.dev/github.com/evcorehq/ocppcore): the API
  reference and the runnable examples.
- [docs/](docs/README.md): design notes and architecture decision records.
- [docs/testing.md](docs/testing.md): the testing policy: the test
  levels, what a change owes, and how to run each level.
- [AGENTS.md](AGENTS.md): the commands and rules for people and coding
  agents who change this repository.
- The README of each package: [engine](engine/README.md),
  [registry](registry/README.md) and [storetest](storetest/README.md).

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). By opening a pull request you accept
the [Contributor License Agreement](CLA.md).

## License

[MIT](LICENSE), copyright Alexis Sánchez.
