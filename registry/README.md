# registry

[![Go Reference](https://pkg.go.dev/badge/github.com/evcorehq/ocppcore/registry.svg)](https://pkg.go.dev/github.com/evcorehq/ocppcore/registry)

Package `registry` knows the stations of a CSMS: their identity, their password,
their security profile, and so whether a station may connect. It serves every
OCPP version and holds no idTag and no business data.

## Who may connect

`Station.Admit` checks a connection request against the security profile of the
station (OCPP 1.6 Security Whitepaper, section 2):

| Profile | The request must have |
| --- | --- |
| 0 | Nothing |
| 1 | The password of the station, without TLS |
| 2 | The password of the station, over TLS |
| 3 | A client certificate that names the station and its owner |

```go
station := registry.New("CS001").
    SetProfile(ocppsecurity.ProfileBasic).SetKey(hash)

next, err := station.Admit(request)
if errors.Is(err, registry.ErrRefused) {
    // Answer 401 Unauthorized.
}
```

Save `next` when it differs from `station`: a station that connects with a new
password or profile ends the old one.

## Change a password or a profile over OCPP

The answer of the station can get lost, so nobody knows which value it uses. The
registry keeps the change open, and the station may connect with both values:

```text
ProposeKey --> the CALL goes out --> Accept    the new password only
                                 --> Discard   the old password only
                                 --> no answer: both, until the station
                                     connects with the new one
```

`ProposeProfile` opens a change of the security profile. `Accept` leaves it
open: the change ends when the station connects with the new profile, because a
station that can't do so goes back to the old one. A profile that is not higher
than the one of the station opens no change, because a station never goes back.
Package [`engine`](../engine) calls these methods for you.

A second change can follow while the first one is open. When the first one ends,
the second stays open.

## Passwords of network profiles

In OCPP 2.1 each network profile of a station can have its own password (B09).
`ProposeKey` takes the slot of the network profile, or an empty slot for the
password of the station:

- A password of a slot replaces the one of that slot only, once the station
  connects with it. The station can go back to its other network profiles.
- `AcceptKey` takes the answer for one slot. It ends the older open passwords of
  that slot, and of no other one.
- A new password of the station clears the one of the slot that the station uses
  (B09.FR.27).
- `SetKey` gives the station one password, and ends all the others.

## Stores

| Store | For |
| --- | --- |
| `Memory` | Tests, and programs that accept to lose the registry in a restart |
| Your own | Implement `Store`, and check it with [`storetest.Stations`](../storetest) |
| `postgres` of [evcorehq/ocpp](https://github.com/evcorehq/ocpp) | PostgreSQL |

A store compares identities without regard to case: `CS001` and `cs001` are one
station. It keeps a salted hash of the password, never the password.

[Back to ocppcore](../README.md)
