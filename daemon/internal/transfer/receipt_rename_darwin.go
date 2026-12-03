package transfer

import "golang.org/x/sys/unix"

func renameExclusive(old, next string) error {
	return unix.RenamexNp(old, next, unix.RENAME_EXCL)
}
