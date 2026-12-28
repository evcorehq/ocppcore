package storetest

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/evcorehq/ocpp16/chargepoint"
	dispatch16 "github.com/evcorehq/ocpp16/dispatch"
	memstore16 "github.com/evcorehq/ocpp16/memstore"
	ocpp16store "github.com/evcorehq/ocpp16/store"
	station201 "github.com/evcorehq/ocpp201/chargingstation"
	memstore201 "github.com/evcorehq/ocpp201/memstore"
	store201 "github.com/evcorehq/ocpp201/store"
	"github.com/evcorehq/ocpp201j"
	station21 "github.com/evcorehq/ocpp21/chargingstation"
	memstore21 "github.com/evcorehq/ocpp21/memstore"
	store21 "github.com/evcorehq/ocpp21/store"
	"github.com/evcorehq/ocpp21j"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/engine"
	"github.com/evcorehq/ocppcore/internal/accepting"
	"github.com/evcorehq/ocppcore/registry"
)

// The checks that each version has.
const (
	notFound   = "NotFound"
	keepsState = "KeepsState"

	chargePoint     = "ChargePoint"
	chargingStation = "ChargingStation"
)

// noID is below every transactionId.
const noID = 0

// givenID stands in the frames for the transactionId that the store gave.
const givenID = "GIVEN-ID"

// connectedAt is 2026-12-25T10:00:00Z in Unix milliseconds.
const connectedAt = 1_798_192_800_000

// The checks of each version run these CALLs of a station. Each one makes the
// engine use another method of the store.
//
//nolint:gochecknoglobals // constant lists of frames
var (
	frames16 = []string{
		`[2,"1","BootNotification",{"chargePointVendor":"V",` +
			`"chargePointModel":"M"}]`,
		`[2,"2","StatusNotification",{"connectorId":1,` +
			`"errorCode":"NoError","status":"Preparing"}]`,
		`[2,"3","StartTransaction",{"connectorId":1,"idTag":"TAG",` +
			`"meterStart":0,"timestamp":"2026-12-25T10:00:00Z"}]`,
		`[2,"4","MeterValues",{"connectorId":1,"transactionId":` +
			givenID + `,"meterValue":[{"timestamp":"2026-12-25T10:01:00Z",` +
			`"sampledValue":[{"value":"20"}]}]}]`,
		`[2,"5","StopTransaction",{"transactionId":` + givenID +
			`,"meterStop":20,"timestamp":"2026-12-25T10:02:00Z"}]`,
		`[2,"6","Heartbeat",{}]`,
	}
	frames2 = []string{
		`[2,"1","BootNotification",{"reason":"PowerUp",` +
			`"chargingStation":{"model":"M","vendorName":"V"}}]`,
		`[2,"2","StatusNotification",{"timestamp":` +
			`"2026-12-25T10:00:00.5Z","connectorStatus":"Occupied",` +
			`"evseId":1,"connectorId":1}]`,
		`[2,"3","MeterValues",{"evseId":1,"meterValue":[{"timestamp":` +
			`"2026-12-25T10:00:00Z","sampledValue":[{"value":20.5}]}]}]`,
		`[2,"4","NotifyReport",{"requestId":1,"seqNo":0,` +
			`"generatedAt":"2026-12-25T10:00:00Z","reportData":[{` +
			`"component":{"name":"Clock"},"variable":{"name":"Source"},` +
			`"variableAttribute":[{"value":"NTP"}]}]}]`,
		`[2,"5","TransactionEvent",{"eventType":"Started","seqNo":0,` +
			`"timestamp":"2026-12-25T10:00:00Z","triggerReason":` +
			`"CablePluggedIn","transactionInfo":{"transactionId":"T1"}}]`,
		`[2,"6","TransactionEvent",{"eventType":"Ended","seqNo":1,` +
			`"timestamp":"2026-12-25T10:01:00Z","triggerReason":` +
			`"EVDeparted","transactionInfo":{"transactionId":"T1"}}]`,
		`[2,"7","Heartbeat",{}]`,
	}
)

// Store16 checks a store of OCPP 1.6. open returns an empty store.
func Store16(t *testing.T, open func(t *testing.T) dispatch16.Store) {
	t.Helper()

	runAll(t, open, []check[dispatch16.Store]{
		{name: notFound, run: checkNotFound16},
		{name: keepsState, run: checkState16},
		{name: "TransactionIds", run: checkTransactionIDs},
	})
}

// Store201 checks a store of OCPP 2.0.1. open returns an empty store.
func Store201(t *testing.T, open func(t *testing.T) store201.Store) {
	t.Helper()

	runAll(t, open, []check[store201.Store]{
		{name: notFound, run: checkNotFound201},
		{name: keepsState, run: checkState201},
	})
}

// Store21 checks a store of OCPP 2.1. open returns an empty store.
func Store21(t *testing.T, open func(t *testing.T) store21.Store) {
	t.Helper()

	runAll(t, open, []check[store21.Store]{
		{name: notFound, run: checkNotFound21},
		{name: keepsState, run: checkState21},
	})
}

// handle gives each frame to an Engine with the stores of config. Every CALL
// must get a CALLRESULT.
func handle(
	t *testing.T,
	config engine.Config,
	subprotocol string,
	frames []string,
) {
	t.Helper()

	stations := new(registry.Memory)
	config.Stations = stations
	config.Decider16 = accepting.Decider16{Decider: nil}
	config.Decider201 = accepting.Decider201{Decider: nil}
	config.Decider21 = accepting.Decider21{Decider: nil}
	served := engine.New(config)

	expectOK(t, create, stations.Create(t.Context(), registry.New(station)))

	session := emptySession(connectionOne, unsaved)
	session.Identity = station
	session.Subprotocol = subprotocol
	// Every store gets the messages at the same time, so the states compare.
	session.ConnectedAt = time.UnixMilli(connectedAt).UTC()

	var given string

	for _, frame := range frames {
		step := handleOne(
			t, served, session, strings.ReplaceAll(frame, givenID, given),
		)
		session = step.Session

		if id := transactionID(t, step.Answer); id != "" {
			given = id
		}
	}
}

// transactionID returns the transactionId of an answer, or an empty text.
func transactionID(t *testing.T, answer engine.Message) string {
	t.Helper()

	var started struct {
		TransactionID json.Number `json:"transactionId"`
	}

	expectOK(t, "Unmarshal", json.Unmarshal(answer.Payload, &started))

	return started.TransactionID.String()
}

func handleOne(
	t *testing.T,
	served *engine.Engine,
	session ocppcore.Session,
	frame string,
) engine.Step {
	t.Helper()

	message, err := served.Read(session.Subprotocol, []byte(frame))
	expectOK(t, "Read", err)

	step, err := served.Receive(
		t.Context(), session, message, session.ConnectedAt,
	)
	expectOK(t, message.Action, err)
	expectOK(t, message.Action, step.Fault)
	expectf(t, step.Answer.Kind == engine.KindCallResult,
		"%s: answer %s", message.Action, step.Answer.Frame)

	return step
}

// expectSame reports a store that gives back another state than the in-memory
// store.
func expectSame(t *testing.T, what string, got, want any) {
	t.Helper()

	expectf(t, reflect.DeepEqual(got, want),
		"%s = %+v, want %+v", what, got, want)
}

func checkNotFound16(t *testing.T, store dispatch16.Store) {
	t.Helper()

	_, err := store.ChargePoint(t.Context(), station)
	expectError(t, chargePoint, err, ocpp16store.ErrNotFound)

	id, err := store.NextTransactionId(t.Context())
	expectOK(t, "NextTransactionId", err)

	_, err = store.Transaction(t.Context(), station, id)
	expectError(t, "Transaction", err, ocpp16store.ErrNotFound)
}

// The store gives back the state that the in-memory store of the version
// gives back.
func checkState16(t *testing.T, store dispatch16.Store) {
	t.Helper()

	memory := memstore16.New()

	for _, each := range []dispatch16.Store{store, memory} {
		handle(t, config16(each), engine.OCPP16, frames16)
	}

	got, err := store.ChargePoint(t.Context(), stationLower)
	expectOK(t, chargePoint, err)

	want, err := memory.ChargePoint(t.Context(), stationLower)
	expectOK(t, chargePoint, err)
	expectSame(t, chargePoint, inUTC16(got), inUTC16(want))
}

// inUTC16 returns the Charge Point with the times of its reports in UTC. A
// database can give a time in another zone, which is the same time.
func inUTC16(from chargepoint.ChargePoint) chargepoint.ChargePoint {
	for _, connector := range from.Connectors() {
		report, _ := from.Status(connector)
		from, _ = from.ReportStatus(report.Request, report.ReceivedAt.UTC())
	}

	return from
}

// No two transactions get the same transactionId (OCPP 1.6 section 4.8).
func checkTransactionIDs(t *testing.T, store dispatch16.Store) {
	t.Helper()

	var ids [workers]int32

	for _, err := range race(func(worker int) error {
		id, err := store.NextTransactionId(t.Context())
		ids[worker] = id.Value()

		return err //nolint:wrapcheck // the check reports it.
	}) {
		expectOK(t, "NextTransactionId", err)
	}

	given := make(map[int32]bool)

	for _, id := range ids {
		expectf(t, id > noID, "transactionId = %d, want a positive one", id)
		expectf(t, !given[id], "transactionId %d given twice", id)

		given[id] = true
	}
}

func checkNotFound21(t *testing.T, store store21.Store) {
	t.Helper()

	_, err := store.ChargingStation(t.Context(), identity21(t, station))
	expectError(t, chargingStation, err, store21.ErrNotFound)
}

func checkState21(t *testing.T, store store21.Store) {
	t.Helper()

	memory := memstore21.New()

	for _, each := range []store21.Store{store, memory} {
		handle(t, config21(each), engine.OCPP21, frames2)
	}

	identity := identity21(t, stationLower)

	got, err := store.ChargingStation(t.Context(), identity)
	expectOK(t, chargingStation, err)

	want, err := memory.ChargingStation(t.Context(), identity)
	expectOK(t, chargingStation, err)
	expectSame(t, chargingStation, inUTC21(got), inUTC21(want))
}

// inUTC21 is inUTC16 for a Charging Station.
func inUTC21(
	from station21.ChargingStation,
) station21.ChargingStation {
	for _, report := range from.Statuses() {
		from = from.ReportStatus(report.Request, report.ReceivedAt.UTC())
	}

	return from
}

func identity21(t *testing.T, name string) ocpp21j.ChargingStationIdentity {
	t.Helper()

	identity, err := ocpp21j.NewChargingStationIdentity(name)
	expectOK(t, "NewChargingStationIdentity", err)

	return identity
}

func checkNotFound201(t *testing.T, store store201.Store) {
	t.Helper()

	_, err := store.ChargingStation(t.Context(), identity201(t, station))
	expectError(t, chargingStation, err, store201.ErrNotFound)
}

func checkState201(t *testing.T, store store201.Store) {
	t.Helper()

	memory := memstore201.New()

	for _, each := range []store201.Store{store, memory} {
		handle(t, config201(each), engine.OCPP201, frames2)
	}

	identity := identity201(t, stationLower)

	got, err := store.ChargingStation(t.Context(), identity)
	expectOK(t, chargingStation, err)

	want, err := memory.ChargingStation(t.Context(), identity)
	expectOK(t, chargingStation, err)
	expectSame(t, chargingStation, inUTC201(got), inUTC201(want))
}

// inUTC201 is inUTC16 for a Charging Station.
func inUTC201(
	from station201.ChargingStation,
) station201.ChargingStation {
	for _, report := range from.Statuses() {
		from = from.ReportStatus(report.Request, report.ReceivedAt.UTC())
	}

	return from
}

func identity201(t *testing.T, name string) ocpp201j.ChargingStationIdentity {
	t.Helper()

	identity, err := ocpp201j.NewChargingStationIdentity(name)
	expectOK(t, "NewChargingStationIdentity", err)

	return identity
}

func config16(store dispatch16.Store) engine.Config {
	var config engine.Config

	config.Store16 = store

	return config
}

func config201(store store201.Store) engine.Config {
	var config engine.Config

	config.Store201 = store

	return config
}

func config21(store store21.Store) engine.Config {
	var config engine.Config

	config.Store21 = store

	return config
}
