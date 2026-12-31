//go:build !phara_presence_managed_fixture

package main

import (
	"context"
	"errors"
)

func presenceManagedFixtureProof(context.Context, string) error {
	return errors.New("synthetic presence fixture unavailable")
}
