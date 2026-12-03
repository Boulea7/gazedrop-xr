//go:build darwin || linux

package transfer

import (
	"fmt"
	"os"
	"syscall"
)

// ReceiptRecoverySupported identifies platforms with the private-file and
// atomic publication guarantees needed by the persistent receiver journal.
const ReceiptRecoverySupported = true

func fileIdentity(info os.FileInfo) string {
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Ino != 0 {
		return fmt.Sprintf("%x-%x", uint64(st.Dev), st.Ino)
	}
	return ""
}
