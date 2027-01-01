# engine

[![Go Reference](https://pkg.go.dev/badge/github.com/evcorehq/ocppcore/engine.svg)](https://pkg.go.dev/github.com/evcorehq/ocppcore/engine)

Package `engine` applies the rules of OCPP 1.6, 2.0.1 and 2.1 to the messages of
a station, for the CSMS side. It is the package to start with: one `Engine`
serves the three versions.

It has no database, no network and no goroutines. You give it stores, messages
and the time that they arrived. It gives back what changes. It reads the clock
only for the `currentTime` that it sends to a station.

## How a message goes through

```text
frame --> Read --> Expire --> Receive --> CancelLate --> Flush --> Save
           |                                                        |
           +-- *MalformedError: write its Reply                     v
                                         Save again <-- Written <-- write
```

| Method | What it does |
| --- | --- |
| `Read` | Parses a frame of the station, or a CALL of the CSMS |
| `Receive` | Handles a message of the station and returns a `Step`: the new session, the answer and the CALL that it ended |
| `Repeat` | Handles a message that arrived before: a station of OCPP 2.0.1 or 2.1 gets its answer again |
| `Send` | Checks a CALL of the CSMS against the spec and queues it |
| `Discard` | Takes back what `Send` opened, for a CALL that never went out |
| `Allows` | Tells whether a version allows an identity |
| `Subprotocols` | Lists the versions that the `Engine` serves |

`Expire`, `CancelLate`, `Flush` and `Written` are methods of
[`ocppcore.Session`](https://pkg.go.dev/github.com/evcorehq/ocppcore#Session), and
`Save` is one of `ocppcore.SessionStore`. The package documentation lists the
steps in full.

## Use it

Give a store for each version that you serve. The `Engine` refuses the others.

```go
var config engine.Config

config.Stations = new(registry.Memory)
config.Store16 = memstore.New()

csms := engine.New(config)
```

Without a `Decider` each business answer is the fallback of the spec. A CSMS
sets `Decider16`, `Decider201` or `Decider21` to give its own.

[`example_functional_test.go`](example_functional_test.go) holds a whole CSMS in
memory, which `go test` runs.

## Files

| File | What it holds |
| --- | --- |
| `engine.go` | `Engine` and `Config` |
| `message.go` | `Message`, `Kind`, `Step` and the errors |
| `version16.go`, `version201.go`, `version21.go` | What differs between the versions, behind one internal interface |
| `changes.go` | The changes of a password or a security profile (A01, A05, B09) |

To add a rule, first find who has it: a rule of one version belongs to
[ocpp16](https://github.com/evcorehq/ocpp16),
[ocpp201](https://github.com/evcorehq/ocpp201) or
[ocpp21](https://github.com/evcorehq/ocpp21).

[Back to ocppcore](../README.md)
