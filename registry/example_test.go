//go:build !functional && !integration

package registry_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/evcorehq/ocppcore/registry"
	"github.com/evcorehq/ocppsecurity"
)

// Add a station with security profile 1 and check its connection requests.
func ExampleStation_Admit() {
	key, err := ocppsecurity.ParseAuthorizationKey(
		"30313233343536373839414243444546",
	)
	if err != nil {
		fmt.Println(err)

		return
	}

	hash, err := key.Hash()
	if err != nil {
		fmt.Println(err)

		return
	}

	station := registry.New("CS001").
		SetProfile(ocppsecurity.ProfileBasic).SetKey(hash)

	_, err = station.Admit(registry.Request{
		Identity:      "CS001",
		Authorization: "Basic Q1MwMDE6MDEyMzQ1Njc4OUFCQ0RFRg==",
		Certificate:   nil,
		TLS:           false,
	})
	fmt.Println(err)

	_, err = station.Admit(registry.Request{
		Identity: "CS001", Authorization: "", Certificate: nil, TLS: false,
	})
	fmt.Println(errors.Is(err, registry.ErrRefused))
	// Output:
	// <nil>
	// true
}

// Change the password of a station over OCPP. The answer of the station can
// get lost, so the station may connect with the old password or the new one
// until it uses the new one.
func ExampleStation_ProposeKey() {
	passwords := []string{"0123456789ABCDEF", "FEDCBA9876543210"}
	hashes := make([]ocppsecurity.KeyHash, len(passwords))

	for index, password := range passwords {
		hash, err := ocppsecurity.HashBasicAuthPassword(password)
		if err != nil {
			fmt.Println(err)

			return
		}

		hashes[index] = hash
	}

	station := registry.New("CS001").
		SetProfile(ocppsecurity.ProfileBasic).
		SetKey(hashes[0])

	// The CALL 19223201 carries the new password.
	station = station.ProposeKey(registry.Call{
		MessageID: "19223201", Action: "ChangeConfiguration",
	}, "", hashes[1])

	for _, password := range []string{
		passwords[0], passwords[1], passwords[0],
	} {
		login := base64.StdEncoding.EncodeToString(
			[]byte("CS001:" + password),
		)

		next, err := station.Admit(registry.Request{
			Identity: "CS001", Authorization: "Basic " + login,
			Certificate: nil, TLS: false,
		})
		if err != nil {
			fmt.Println(password, "refused")

			continue
		}

		station = next

		fmt.Println(password, "open changes:", len(station.KeyChanges))
	}
	// Output:
	// 0123456789ABCDEF open changes: 1
	// FEDCBA9876543210 open changes: 0
	// 0123456789ABCDEF refused
}

// Read the registry in pages, in the order of the identities.
func ExampleMemory_Stations() {
	var stations registry.Memory

	ctx := context.Background()

	for _, identity := range []string{"CS003", "CS001", "CS002"} {
		err := stations.Create(ctx, registry.New(identity))
		if err != nil {
			fmt.Println(err)

			return
		}
	}

	const pageSize = 2

	after := ""

	for {
		page, err := stations.Stations(ctx, after, pageSize)
		if err != nil {
			fmt.Println(err)

			return
		}

		for _, station := range page {
			fmt.Println(station.Identity)

			after = station.Identity
		}

		if len(page) < pageSize {
			return
		}
	}
	// Output:
	// CS001
	// CS002
	// CS003
}
