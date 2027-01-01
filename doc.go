// Package ocppcore is the OCPP logic of a CSMS, without a database. It serves
// OCPP 1.6, 2.0.1 and 2.1. A team connects it to its own database: it writes
// the stores and checks them with package storetest.
//
//   - Package engine applies the rules of the three versions to each message
//     of a station. Start there.
//   - Package registry keeps the password and the security profile of each
//     station, and tells whether a station may connect.
//   - Package storetest checks the stores of a database.
//   - This package holds the session of a station: the rules of OCPP-J that
//     every version shares.
//
// # The session
//
// A [Session] holds the pending CALLs of each direction, the queue of CALLs
// that wait, the order of the frames on the wire, timeouts, and the message
// IDs already taken on a connection.
//
// This package knows no OCPP message name and parses no JSON. The caller,
// package engine for example, tells it what it saw: a CALL with its message ID
// and Action, or the message ID of a CALLRESULT or CALLERROR.
//
// # One CALL in flight per direction
//
// "A Charging Station or CSMS SHALL NOT send a CALL message to the other
// party unless the CALL message it sent before has been responded to or has
// timed out" (OCPP 2.0.1 and 2.1 Part 4 section 4.1.1; OCPP-J 1.6 section
// 4.1.1 says SHOULD NOT). The rule holds per connection, and CALLs from the
// two parties may cross. A [Session] keeps the CALLs of each party apart:
//
//   - [Session.Enqueue] puts a CALL of the CSMS in the outbox. It waits
//     there while another CALL of the CSMS is in flight, so the CSMS keeps
//     one CALL in flight, and queued CALLs go out in order.
//   - [Session.Resolve] ends the CALL of the CSMS that a CALLRESULT or
//     CALLERROR of the station answers.
//   - [Session.Receive] records a CALL of the station. The rule binds the
//     sender and gives the receiver none, so it takes a second CALL while
//     the first is pending, and the CSMS answers both.
//   - [Session.Answer] ends a CALL of the station and puts its CALLRESULT or
//     CALLERROR in the outbox.
//
// # The outbox
//
// The CSMS writes to the wire only through [Session.Flush]. Flush takes the
// frames that may go, in the order they were added: every answer, and the
// next queued CALL once no CALL of the CSMS is in flight. So a CALLRESULT
// reaches the wire before any CALL of the CSMS that follows it, and an
// answer never waits behind a queued CALL. The outbox is part of the
// Session, so it is saved with it.
//
// An answer stays in the outbox until the caller reports with
// [Session.Written] that it wrote it. [Session.Repeat] puts a written answer in
// the outbox again, for a station that sends its CALL again. [Session.Cancel]
// takes back a queued CALL that nobody waits for any more.
//
// # Timeouts
//
// [Session.Expire] drops the CALLs that have timed out at the time it is
// given, in both directions. The timeout is [Session.Timeout], or
// [ResponseTimeout] when that is zero. [Session.Deadline] tells the caller
// when to call Expire next. No method reads the clock: the caller passes
// the time, so tests and every core instance agree on it.
//
// Resolve ignores the deadline, so a late answer still ends its CALL. Every
// caller calls Expire first, then the method of the message, then CancelLate,
// then Flush, so that a CALL that timed out is dropped the same way in every
// version engine.
//
// [Session.CancelLate] drops the queued CALLs whose [Outgoing.Deadline] has
// passed. Flush does not look at that deadline.
//
// The package returns errors and leaves the decision to the caller. It
// never panics, logs or exits.
//
// # A new connection
//
// When a station connects again, the caller saves an empty Session for the
// new connection, with the Revision of the old one, and reports each CALL of
// [Session.Unanswered] as failed. Which connection of a station counts is not
// a rule of OCPP, so the caller decides it. Station identities are compared
// without regard to case (OCPP 2.0.1 and 2.1 Part 2, identifierString).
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
// store in memory.
//
// Each save gives the Session a new Revision, and Save refuses a Session that
// another process saved in the meantime. So two processes never save over each
// other. A Revision never comes back, also not after [SessionStore.Delete].
//
// The caller saves the Session that Flush returns before it hands the
// frames to the wire, and saves again after [Session.Written]. A process
// that stops between the two saves loses no answer: the next Flush returns
// it again, so an answer reaches the wire at least once. A CALL of the CSMS
// goes out at most once: if it was not written, it times out. Sending it
// again could make the station act on it twice.
package ocppcore
