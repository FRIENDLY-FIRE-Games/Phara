//go:build !linux

package platform

func CheckPresencePrivateMetadata(role string) error { return errPresenceMetadata }
