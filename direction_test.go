//go:build !functional && !integration

package ocppcore_test

import (
	"testing"

	"github.com/evcorehq/ocppcore"
)

func TestDirectionString(t *testing.T) {
	t.Parallel()

	tests := map[ocppcore.Direction]string{
		ocppcore.CSMSToStation: "CSMSToStation",
		ocppcore.StationToCSMS: "StationToCSMS",
		zeroDirection:          "Direction(0)",
		unknownDirection:       "Direction(3)",
	}

	for direction, want := range tests {
		got := direction.String()
		if got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	}
}
