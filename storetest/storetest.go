// Package storetest checks that the stores of a database keep the rules of
// ocppcore. A team that connects ocppcore to its own database runs these
// checks in the tests of its stores:
//
//	func TestSessions(t *testing.T) {
//		storetest.Sessions(t, func(t *testing.T) ocppcore.SessionStore {
//			return mydb.NewSessions(emptyDatabase(t))
//		})
//	}
//
// There is one function for each port: [Sessions], [Stations], [Store16],
// [Store201] and [Store21]. Each check opens a store of its own, which must be
// empty. The checks run in parallel.
//
// The checks use only the methods of the port. So a store that keeps more than
// the port asks for, for example to serve reports, tests that part itself.
package storetest

import (
	"errors"
	"sync"
	"testing"
	"time"
)

const (
	station      = "CS001"
	stationLower = "cs001"
	otherStation = "CS002"
	// workers is how many goroutines use a store at once.
	workers = 8
	// oneWinner is how many of them may win.
	oneWinner = 1
)

// check is one check of a store of type S.
type check[S any] struct {
	run  func(t *testing.T, store S)
	name string
}

// runAll runs each check with an empty store of its own.
func runAll[S any](
	t *testing.T,
	open func(t *testing.T) S,
	checks []check[S],
) {
	t.Helper()

	for _, each := range checks {
		t.Run(each.name, func(t *testing.T) {
			t.Parallel()

			each.run(t, open(t))
		})
	}
}

// expectOK stops the check when err is not nil.
func expectOK(t *testing.T, method string, err error) {
	t.Helper()

	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
}

// expectError reports a method that did not return want.
func expectError(t *testing.T, method string, got, want error) {
	t.Helper()

	if !errors.Is(got, want) {
		t.Errorf("%s: %v, want %v", method, got, want)
	}
}

// expectf reports a condition that does not hold.
//
//nolint:revive // holds is the condition, not a flag.
func expectf(t *testing.T, holds bool, format string, args ...any) {
	t.Helper()

	if !holds {
		t.Errorf(format, args...)
	}
}

// race runs work in several goroutines at once, and returns their errors.
func race(work func(worker int) error) []error {
	var group sync.WaitGroup

	errs := make([]error, workers)

	for worker := range workers {
		group.Go(func() { errs[worker] = work(worker) })
	}

	group.Wait()

	return errs
}

// expectOneWinner reports a race that more or less than one worker won, or
// that another worker lost with an error other than want.
func expectOneWinner(t *testing.T, errs []error, want error) {
	t.Helper()

	var wins int

	for _, err := range errs {
		if err == nil {
			wins++
		} else {
			expectError(t, "a worker that lost", err, want)
		}
	}

	expectf(t, wins == oneWinner, "%d workers won, want 1", wins)
}

// now returns the time with the precision that every database keeps.
func now() time.Time {
	return time.Now().UTC().Truncate(time.Millisecond)
}
