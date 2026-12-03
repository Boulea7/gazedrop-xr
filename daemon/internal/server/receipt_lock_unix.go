//go:build darwin || linux

package server

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// Lock the receiver directory itself so concurrent launches share a single decision writer.
func lockReceiptDirectory(path string) (*os.File, error) {
	if path == "" {
		return nil, nil
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, err
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	dir := os.NewFile(uintptr(fd), path)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&0o077 != 0 {
		dir.Close()
		return nil, errors.New("received files require an owner-private directory")
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		dir.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errors.New("another companion is already using this receiver's staged files")
		}
		return nil, err
	}
	return dir, nil
}
