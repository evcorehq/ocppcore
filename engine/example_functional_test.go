//go:build !unit && !integration

package engine_test

import (
	"context"
	"fmt"
	"time"

	"github.com/evcorehq/ocpp16/memstore"
	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/engine"
	"github.com/evcorehq/ocppcore/registry"
)

// memoryCSMS is a CSMS without a database: all its stores are in memory. A
// CSMS with a database has other stores and the same steps.
type memoryCSMS struct {
	engine   *engine.Engine
	sessions ocppcore.MemoryStore
}

// receive handles a frame that the station sent.
func (c *memoryCSMS) receive(ctx context.Context, frame string) error {
	message, err := c.engine.Read(engine.OCPP16, []byte(frame))
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}

	session, err := c.sessions.Load(ctx, "CP001")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}

	step, err := c.engine.Receive(ctx, session, message, time.Now())
	if err != nil {
		return fmt.Errorf("receive: %w", err)
	}

	return c.write(ctx, step.Session, step.Taken...)
}

// send sends a CALL to the station.
func (c *memoryCSMS) send(ctx context.Context, frame string) error {
	message, err := c.engine.Read(engine.OCPP16, []byte(frame))
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}

	session, err := c.sessions.Load(ctx, "CP001")
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}

	session, err = c.engine.Send(ctx, session, message)
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}

	return c.write(ctx, session)
}

// write saves the session, and then writes the frames that may go out.
func (c *memoryCSMS) write(
	ctx context.Context,
	session ocppcore.Session,
	taken ...ocppcore.MessageKey,
) error {
	session, frames := session.Flush(time.Now())

	session, err := c.sessions.Save(ctx, session, taken...)
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}

	for _, out := range frames {
		fmt.Println("to CP001:", out.Frame)
	}

	_, err = c.sessions.Save(ctx, session.Written(frames))
	if err != nil {
		return fmt.Errorf("save: %w", err)
	}

	return nil
}

// Run a CSMS without a database. A Charge Point of OCPP 1.6 sends a
// DataTransfer.req, and the CSMS sends it a ClearCache.req.
func Example() {
	var (
		config  engine.Config
		session ocppcore.Session
	)

	config.Stations = new(registry.Memory)
	config.Store16 = memstore.New()

	csms := memoryCSMS{
		engine: engine.New(config), sessions: ocppcore.MemoryStore{},
	}
	ctx := context.Background()

	// The Charge Point connects: save an empty session.
	session.Identity = "CP001"
	session.ConnectionId = "conn-1"
	session.Subprotocol = engine.OCPP16

	err := csms.write(ctx, session)
	if err != nil {
		fmt.Println(err)
	}

	err = csms.receive(
		ctx, `[2,"19223201","DataTransfer",{"vendorId":"org.example"}]`,
	)
	if err != nil {
		fmt.Println(err)
	}

	err = csms.send(ctx, `[2,"csms-1","ClearCache",{}]`)
	if err != nil {
		fmt.Println(err)
	}
	// Output:
	// to CP001: [3,"19223201",{"status":"UnknownVendorId"}]
	// to CP001: [2,"csms-1","ClearCache",{}]
}
