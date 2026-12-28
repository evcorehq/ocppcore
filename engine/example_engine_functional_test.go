//go:build !unit && !integration

package engine_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/evcorehq/ocpp16/memstore"
	memstore201 "github.com/evcorehq/ocpp201/memstore"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/engine"
	"github.com/evcorehq/ocppcore/registry"
)

// A CALL without a payload is not valid OCPP-J. The error holds the CALLERROR
// that answers it.
func ExampleEngine_Read_malformed() {
	var config engine.Config

	config.Store16 = memstore.New()

	_, err := engine.New(config).Read(
		engine.OCPP16, []byte(`[2,"19223201","Heartbeat"]`),
	)

	malformed, isMalformed := errors.AsType[*engine.MalformedError](err)
	if isMalformed {
		fmt.Printf("%s\n", malformed.Reply)
	}
	// Output:
	// [4,"19223201","FormationViolation","",{}]
}

// The Engine refuses a CALL that the spec does not allow, here an
// AuthorizationKey with fewer than 16 bytes, so it never reaches the station.
func ExampleEngine_Send() {
	var (
		config  engine.Config
		session ocppcore.Session
	)

	stations := new(registry.Memory)
	config.Stations = stations
	config.Store16 = memstore.New()
	session.Identity = "CP001"
	session.Subprotocol = engine.OCPP16

	ctx := context.Background()

	err := stations.Create(ctx, registry.New("CP001"))
	if err != nil {
		fmt.Println(err)

		return
	}

	csms := engine.New(config)

	for _, frame := range []string{
		`[2,"csms-1","ChangeConfiguration",` +
			`{"key":"AuthorizationKey","value":"0011"}]`,
		`[2,"csms-2","ClearCache",{}]`,
	} {
		call, err := csms.Read(engine.OCPP16, []byte(frame))
		if err != nil {
			fmt.Println(err)

			return
		}

		next, err := csms.Send(ctx, session, call)
		fmt.Println(
			call.Action, len(next.Outbox),
			errors.Is(err, engine.ErrInvalidCall),
		)
	}
	// Output:
	// ChangeConfiguration 0 true
	// ClearCache 1 false
}

// OCPP 2.0.1 does not allow a colon in the identity of a station, and OCPP 1.6
// does. The Engine below does not serve OCPP 2.1.
func ExampleEngine_Allows() {
	var config engine.Config

	config.Store16 = memstore.New()
	config.Store201 = memstore201.New()

	csms := engine.New(config)

	fmt.Println(csms.Subprotocols())

	for _, version := range []string{
		engine.OCPP16, engine.OCPP201, engine.OCPP21,
	} {
		fmt.Println(version, csms.Allows(version, "site:7"))
	}
	// Output:
	// [ocpp1.6 ocpp2.0.1]
	// ocpp1.6 true
	// ocpp2.0.1 false
	// ocpp2.1 false
}
