//go:build !darwin && !linux

package transfer

import (
	"errors"
	"os"
)

const ReceiptRecoverySupported = false

func fileIdentity(os.FileInfo) string { return "" }
func renameExclusive(_, _ string) error {
	return errors.New("this destination does not support atomic file publication")
}
