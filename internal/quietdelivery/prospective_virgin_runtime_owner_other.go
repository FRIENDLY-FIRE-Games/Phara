//go:build !linux

package quietdelivery

import "os"

// No protected production startup role on non-Linux platforms.
func virginRoleFileOwner(os.FileInfo)bool{return false}
