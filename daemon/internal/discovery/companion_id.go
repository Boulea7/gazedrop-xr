package discovery

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CompanionPeerID gives a default companion a stable public ID in its own staging directory.
func CompanionPeerID(staging string) (string, error) {
	if strings.TrimSpace(staging) == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		staging = filepath.Join(home, ".gazedrop", "staging")
	}
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(staging, "companion-id")
	id, err := readCompanionID(path)
	if !errors.Is(err, os.ErrNotExist) {
		return id, err
	}
	id = "gd-" + rand.Text()
	tmp, err := os.CreateTemp(staging, ".companion-id-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err = io.WriteString(tmp, id+"\n"); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err = errors.Join(err, closeErr); err != nil {
		return "", err
	}
	// Concurrent first launches must agree before either one announces an identity.
	if err = os.Link(tmp.Name(), path); errors.Is(err, os.ErrExist) {
		return readCompanionID(path)
	}
	return id, err
}

func readCompanionID(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 81 {
		return "", errors.New("invalid companion identity file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(b))
	if !strings.HasPrefix(id, "gd-") || !forwardPeerID.MatchString(id) {
		return "", errors.New("invalid companion identity")
	}
	return id, nil
}
