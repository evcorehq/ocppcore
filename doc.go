// Package ocppcore holds the OCPP-J session mechanics that every OCPP
// version shares: pending CALLs, timeouts and message IDs.
//
// OCPP-J allows one CALL in flight per direction on each connection, and a
// CALL that gets no answer times out (OCPP-J 1.6 section 4.1.1; OCPP 2.0.1
// and 2.1 Part 4 section 4.1.1). A sender never uses a message ID twice on
// one connection (section 4.1.4). This package keeps those rules for every
// version.
//
// The package knows no OCPP message name and parses no JSON: the caller
// parses each message with the OCPP-J library of its version. It keeps no
// state in memory, and imports only the standard library.
package ocppcore
