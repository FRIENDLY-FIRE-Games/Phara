package platform

import (
	"errors"
	"os"
)

var errPresenceMetadata = errors.New("private presence metadata unavailable")

func presenceRuntimeNames(role string) ([]string, error) {
	switch role {
	case "owner":
		return []string{"app-cert.pem", "app-key.pem", "peer-ca.pem", "direct-peer-spki", "direct-request", "direct-response"}, nil
	case "messenger":
		return []string{"owner-ca.pem", "owner-spki", "direct-client-cert.pem", "direct-client-key.pem", "direct-request", "direct-response"}, nil
	default:
		return nil, errPresenceMetadata
	}
}
func validPresencePrivateMetadata(mode os.FileMode, size int64, uid, gid, nlink uint64) bool {
	return mode.IsRegular() && mode.Perm() == 0440 && size > 0 && size <= 65536 && uid == 0 && gid == 10001 && nlink == 1
}
