# storetest

[![Go Reference](https://pkg.go.dev/badge/github.com/evcorehq/ocppcore/storetest.svg)](https://pkg.go.dev/github.com/evcorehq/ocppcore/storetest)

Package `storetest` tells you whether your database keeps the rules of
`ocppcore`. Write the stores, run these checks in their tests, and the engine
works on your own tables.

| Check | Port | Memory version to compare with |
| --- | --- | --- |
| `Sessions` | `ocppcore.SessionStore` | `ocppcore.MemoryStore` |
| `Stations` | `registry.Store` | `registry.Memory` |
| `Store16` | `dispatch.Store` of ocpp16 | `memstore` of ocpp16 |
| `Store201` | `store.Store` of ocpp201 | `memstore` of ocpp201 |
| `Store21` | `store.Store` of ocpp21 | `memstore` of ocpp21 |

## Use it

```go
func TestSessions(t *testing.T) {
    storetest.Sessions(t, func(t *testing.T) ocppcore.SessionStore {
        return mydb.NewSessions(emptyDatabase(t))
    })
}
```

- `open` runs once for each check and must return an empty store. Give each check
  a database or a schema of its own, because the checks run in parallel.
- Run them on the real database server. A fake one hides the errors that matter:
  two saves at once, and a save that stops half way.
- The checks use only the methods of the port. When your store also serves
  reports, test that part yourself.

## Read a failure

Each check is a subtest with the name of the rule. Run one alone with its name:

```sh
go test -run 'TestSessions/<name of the check>' ./mydb
```

`storetest_functional_test.go` runs every check on the stores in memory, so it
shows a complete use of the package.

[Back to ocppcore](../README.md)
