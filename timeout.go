package ocppcore

import "time"

// ResponseTimeout is the default time a party waits for the CALLRESULT or
// CALLERROR of a CALL before the CALL has timed out. [Session.Timeout]
// replaces it for one connection.
//
// OCPP-J leaves the value to the implementation: "Implementations are free
// to choose this timeout interval. It is RECOMMENDED that they take into
// account the kind of network used to communicate with the other party"
// (OCPP-J 1.6 section 4.1.1; OCPP 2.0.1 and 2.1 Part 4 section 4.1.1). OCPP
// 1.6 errata v4.0 item 3.82 adds the MessageTimeout configuration key for
// the same reason. OCPP 2.0.1 Part 2 gives the value used here as its
// guideline for the messageTimeout field of NetworkConnectionProfileType:
// "use 30 seconds as a starting point".
//
// A [PendingCall] gets its deadline from the timeout of its Session in both
// directions. For a CALL from the station, the deadline is the moment the
// station stops waiting, so a CALLRESULT sent after it is lost.
const ResponseTimeout = 30 * time.Second
