// Package engine applies the rules of OCPP 1.6, 2.0.1 and 2.1 to the messages
// of a station, for the CSMS side. It joins the engines of the three versions
// (ocpp16, ocpp201 and ocpp21) behind one [Engine], and adds what they share:
//
//   - The answer to each malformed message (OCPP-J section 4.2.3).
//   - The changes of the password and of the security profile of a station,
//     also when an answer is lost (use cases A01, A05 and B09).
//   - The check of the serialNumber in security profile 3 (OCPP 2.0.1 and
//     2.1, B01.FR.11).
//   - The rules for a CALL of the CSMS, before it goes out.
//
// The package has no database, no network and no goroutines. The caller gives
// it stores that it wrote for its own database, and checks them with package
// storetest. Until then the in-memory stores work: [registry.Memory],
// [ocppcore.MemoryStore] and the memstore package of each version engine.
//
// # One message of a station
//
// The caller holds the station, so that no other process handles it at the
// same time. Then it takes these steps:
//
//  1. [Engine.Read] parses the frame. For a [*MalformedError] the caller
//     writes its Reply to the wire. When AnswerTo names a CALL of the CSMS, it
//     also ends that CALL with [ocppcore.Session.Resolve]. It drops a frame
//     that gives [ErrIgnored].
//  2. It loads the session, and drops the CALLs that timed out with
//     [ocppcore.Session.Expire].
//  3. [Engine.Receive] handles the message, and returns a [Step]. Step.Dropped
//     names the CALLs of the CSMS that no longer go out. The caller
//     calls [Engine.Repeat] in its place for a CALL or SEND that
//     [ocppcore.SessionStore.Seen] knows, because it was delivered before.
//  4. It takes back the CALLs that did not go out in time with
//     [ocppcore.Session.CancelLate], and the frames that may go out with
//     [ocppcore.Session.Flush]. It saves the session with Step.Taken.
//  5. It writes the frames to the wire, and saves the session that
//     [ocppcore.Session.Written] returns.
//
// A CALL of the CSMS takes the same steps, with [Engine.Send] in place of
// Engine.Receive. For a CALL that never went out, the caller calls
// [Engine.Discard] once the session without the CALL is saved.
//
// # A connection request of a station
//
// [registry.Station.Admit] tells whether a station may connect. The caller
// then saves an empty [ocppcore.Session] for the new connection.
//
// Proposal: the names in this package are open for review until v1.0.0.
package engine
