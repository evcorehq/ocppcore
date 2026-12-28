//go:build !functional && !integration

package ocppcore_test

import (
	"testing"

	"github.com/evcorehq/ocppcore"
	"github.com/evcorehq/ocppcore/storetest"
)

func TestMemoryStore(t *testing.T) {
	t.Parallel()

	storetest.Sessions(t, func(*testing.T) ocppcore.SessionStore {
		return new(ocppcore.MemoryStore)
	})
}
