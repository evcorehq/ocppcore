// Package ocppcore holds the session mechanics of OCPP-J that every OCPP
// version shares: the pending CALL of each direction, its timeout, and the
// message IDs already taken on a connection.
//
// The package knows no OCPP message name and parses no JSON. The caller
// parses each message with the OCPP-J library of its version (such as
// github.com/evcorehq/ocpp16j or github.com/evcorehq/ocpp21j) and tells
// the package what it saw: a CALL with its message ID and Action, or the
// message ID of a CALLRESULT or CALLERROR. It imports only the standard
// library.
//
// # One CALL in flight per direction
//
// "A Charging Station or CSMS SHALL NOT send a CALL message to the other
// party unless the CALL message it sent before has been responded to or has
// timed out" (OCPP 2.0.1 and 2.1 Part 4 section 4.1.1; OCPP-J 1.6 section
// 4.1.1 says SHOULD NOT). The rule holds per connection, and CALLs from the
// two parties may cross. A [Session] therefore keeps one [PendingCall] for
// each [Direction]:
//
//   - [Session.Begin] records a CALL, or returns [ErrCallInFlight] while the
//     CALL before it is still pending.
//   - [Session.Resolve] ends the CALL that a CALLRESULT or CALLERROR answers.
//   - [Session.Expire] drops the CALLs that have timed out. The timeout is
//     [Session.Timeout], or [ResponseTimeout] when that is zero.
//
// Resolve ignores the deadline, so a late answer still ends its CALL. Every
// caller calls Expire first, then Resolve, so that a CALL that timed out is
// dropped the same way in every version engine.
//
// The package returns errors and leaves the decision to the caller. It
// never panics, logs or exits.
//
// # SEND and CALLRESULTERROR
//
// OCPP 2.1 adds two message types. A SEND "does not expect a response" and
// may be sent "at any time, i.e. there is no need to wait for the
// CALLRESULT of the previous CALL message" (OCPP 2.1 Part 4 section 4.2.4).
// A CALLRESULTERROR answers a CALLRESULT that "could not be processed"
// (section 4.2.3). Neither opens or ends a pending CALL, so the caller does
// not pass them to a Session.
//
// # No state in memory
//
// A Session is a value, and its methods return a new one. The caller loads
// it from a [SessionStore], applies one message and saves it, so any
// process can serve any station and none keeps a session in memory. The
// store also remembers the message IDs taken, because the link that brings
// the messages may deliver one twice. [SessionStore.Save] stores the Session
// and records the message ID in one atomic step, so a process that stops
// half way never loses a CALL nor applies it twice. [MemoryStore] is the
// store in memory; the engine keeps it in PostgreSQL.
package ocppcore
