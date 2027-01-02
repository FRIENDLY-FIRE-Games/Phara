//go:build !linux

package quietdelivery

import "context"

func writeProtectedVirginSeed(context.Context,[]byte)error{return errVirginSeedProvision}