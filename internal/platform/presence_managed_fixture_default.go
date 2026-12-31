//go:build !phara_presence_managed_fixture

package platform

// Production binaries never admit the synthetic constructor path.
func PresenceManagedFixtureApproved(role string) bool { return false }
