//go:build !unit && !integration

package engine_test

import (
	"testing"
	"time"

	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/engine"
	"github.com/evcorehq/ocppcore/registry"
)

// checkFrame gives a frame of the station to the engine of one version.
func checkFrame(
	t *testing.T,
	served *engine.Engine,
	version string,
	frame []byte,
) {
	t.Helper()

	message, err := served.Read(version, frame)
	if err != nil {
		if message.Kind != (engine.Message{}).Kind || message.Frame != nil {
			t.Errorf("%s: %s: message %+v with %v",
				version, frame, message, err)
		}

		return
	}

	var session ocppcore.Session

	session.Identity = station
	session.ConnectionId = connection
	session.Subprotocol = version

	step, err := served.Receive(t.Context(), session, message, time.Now())
	ok(t, err)

	if message.Kind == engine.KindCall && step.Answer.ID != message.ID {
		t.Errorf("%s: %s got %s", version, frame, step.Answer.Frame)
	}
}

// FuzzEngine sends any frame to the engine of each version. No frame makes it
// panic, and every CALL gets an answer with its message ID.
func FuzzEngine(f *testing.F) {
	for _, frame := range []string{
		boot16, boot2, cleared, clearCache, `[2,"","",{}]`,
		`[2]`, `{`, `[9,"1",{}]`,
		`[4,"1","GenericError","",{}]`, `[5,"1","GenericError","",{}]`,
		`[6,"1","NotifyPeriodicEventStream",{}]`,
		`[2,"1","Authorize",{"idTag":"TAG"}]`,
		`[2,"1","Authorize",{"idToken":{"idToken":"T","type":"Central"}}]`,
	} {
		f.Add([]byte(frame))
	}

	stations := new(registry.Memory)

	err := stations.Create(f.Context(), registry.New(station))
	if err != nil {
		f.Fatal(err)
	}

	f.Fuzz(func(t *testing.T, frame []byte) {
		// Without a Decider the engine answers every action itself.
		config := memoryConfig(stations)
		config.Decider16 = nil
		config.Decider201 = nil
		config.Decider21 = nil
		served := engine.New(config)

		for _, version := range served.Subprotocols() {
			checkFrame(t, served, version, frame)
		}
	})
}
