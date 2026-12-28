// Package accepting holds a Decider for each OCPP version that accepts every
// station and every transaction. The tests and the store checks of ocppcore
// use them.
package accepting

import (
	"context"
	"encoding/json"

	"github.com/evcorehq/ocpp16/chargepoint"
	decider16 "github.com/evcorehq/ocpp16/decider"
	"github.com/evcorehq/ocpp16j"
	boot16 "github.com/evcorehq/ocpp16messages/bootnotification"
	"github.com/evcorehq/ocpp16messages/starttransaction"
	"github.com/evcorehq/ocpp16messages/stoptransaction"
	types16 "github.com/evcorehq/ocpp16types"
	decider201 "github.com/evcorehq/ocpp201/decider"
	"github.com/evcorehq/ocpp201j"
	boot201 "github.com/evcorehq/ocpp201messages/bootnotification"
	event201 "github.com/evcorehq/ocpp201messages/transactionevent"
	decider21 "github.com/evcorehq/ocpp21/decider"
	"github.com/evcorehq/ocpp21j"
	boot21 "github.com/evcorehq/ocpp21messages/bootnotification"
	event21 "github.com/evcorehq/ocpp21messages/transactionevent"
)

// booted is the BootNotification answer, which every version writes the same
// way.
const booted = `{"status":"Accepted","interval":300,` +
	`"currentTime":"2026-12-25T10:00:00Z"}`

// Decider16 accepts every Charge Point of OCPP 1.6. A method that it does not
// have panics.
type Decider16 struct {
	decider16.Decider
}

// BootNotification accepts the Charge Point.
func (Decider16) BootNotification(
	context.Context, chargepoint.Identity, boot16.Req,
) (boot16.Conf, error) {
	return ocpp16j.DecodePayload[boot16.Conf](json.RawMessage(booted))
}

// StartTransaction accepts the idTag.
func (Decider16) StartTransaction(
	context.Context, chargepoint.Identity, starttransaction.Req,
) (types16.IdTagInfo, error) {
	return acceptedTag()
}

// StopTransaction accepts the idTag.
func (Decider16) StopTransaction(
	context.Context, chargepoint.Identity, stoptransaction.Req,
) (types16.IdTagInfo, error) {
	return acceptedTag()
}

func acceptedTag() (types16.IdTagInfo, error) {
	return types16.NewIdTagInfo(types16.IdTagInfoFields{
		Status:      types16.AuthorizationStatusAccepted,
		ExpiryDate:  nil,
		ParentIdTag: nil,
	})
}

// Decider201 accepts every Charging Station of OCPP 2.0.1. A method that it
// does not have panics.
type Decider201 struct {
	decider201.Decider
}

// BootNotification accepts the Charging Station.
func (Decider201) BootNotification(
	context.Context, ocpp201j.ChargingStationIdentity, boot201.Request,
) (boot201.Response, error) {
	return ocpp201j.DecodeResponse[boot201.Response](json.RawMessage(booted))
}

// TransactionEvent takes the event.
func (Decider201) TransactionEvent(
	context.Context, ocpp201j.ChargingStationIdentity, event201.Request,
) (event201.Response, error) {
	return event201.Response{}, nil
}

// Decider21 accepts every Charging Station of OCPP 2.1. A method that it does
// not have panics.
type Decider21 struct {
	decider21.Decider
}

// BootNotification accepts the Charging Station.
func (Decider21) BootNotification(
	context.Context, ocpp21j.ChargingStationIdentity, boot21.Request,
) (boot21.Response, error) {
	return ocpp21j.DecodeResponse[boot21.Response](json.RawMessage(booted))
}

// TransactionEvent takes the event.
func (Decider21) TransactionEvent(
	context.Context, ocpp21j.ChargingStationIdentity, event21.Request,
) (event21.Response, error) {
	return event21.Response{}, nil
}
