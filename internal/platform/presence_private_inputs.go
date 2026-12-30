package platform

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var errPresencePrivateInput = errors.New("protected presence-control input unavailable")

// Exact fixed, regular read-only bind-mounted files. No user-controlled
// arbitrary path, secret logging, or read when the startup flag is OFF.
func ReadPresencePrivateFile(name string) ([]byte, error) {
	switch name {
	case "direct-request", "direct-response", "direct-peer-spki", "audience-request", "audience-peer-spki", "audience-signing-seed", "audience-proof-public-key", "app-cert.pem", "app-key.pem", "peer-ca.pem", "direct-client-cert.pem", "direct-client-key.pem", "owner-ca.pem", "owner-spki", "audience-client-cert.pem", "audience-client-key.pem":
	default:
		return nil, errPresencePrivateInput
	}
	path := filepath.Join("/run/secrets", "phara_presence_"+name)
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0400 && info.Mode().Perm() != 0440 || info.Size() < 1 || info.Size() > 65536 {
		return nil, errPresencePrivateInput
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, errPresencePrivateInput
	}
	defer f.Close()
	actual, e := f.Stat()
	if e != nil || !os.SameFile(info, actual) || !actual.Mode().IsRegular() {
		return nil, errPresencePrivateInput
	}
	raw, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil || len(raw) < 1 || len(raw) > 65536 || int64(len(raw)) != actual.Size() {
		return nil, errPresencePrivateInput
	}
	return raw, nil
}
func ReadPresencePrivateKey(name string) ([]byte, error) {
	raw, e := ReadPresencePrivateFile(name)
	if e != nil {
		return nil, e
	}
	key, e := DecodeServiceSecret(strings.TrimSpace(string(raw)))
	if e != nil {
		return nil, errPresencePrivateInput
	}
	return key, nil
}
func ReadPresencePrivatePin(name string) ([32]byte, error) {
	var pin [32]byte
	key, e := ReadPresencePrivateKey(name)
	if e != nil || len(key) != 32 {
		return pin, errPresencePrivateInput
	}
	copy(pin[:], key)
	return pin, nil
}
