//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd

package discovery

import "syscall"

func mdnsSocketControl(network, address string, c syscall.RawConn) error {
	return nil
}
