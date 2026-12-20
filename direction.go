package ocppcore

import "strconv"

// Direction tells which party sent a CALL. OCPP-J allows one CALL in flight
// per direction on each connection (OCPP-J 1.6 section 4.1.1; OCPP 2.0.1
// and 2.1 Part 4 section 4.1.1), so a [Session] tracks one [PendingCall]
// for each Direction.
type Direction int

const (
	// CSMSToStation is a CALL that the CSMS sent to the station. In OCPP 1.6
	// the CSMS is the Central System and the station is the Charge Point.
	CSMSToStation Direction = iota + 1
	// StationToCSMS is a CALL that the station sent to the CSMS.
	StationToCSMS
)

// String returns the name of the constant, or "Direction(n)" for a value
// that is not one of the constants.
func (d Direction) String() string {
	switch d {
	case CSMSToStation:
		return "CSMSToStation"
	case StationToCSMS:
		return "StationToCSMS"
	default:
		return "Direction(" + strconv.Itoa(int(d)) + ")"
	}
}

// valid reports whether d is one of the constants.
func (d Direction) valid() bool {
	return d == CSMSToStation || d == StationToCSMS
}
