package capsule

import "golang.org/x/sys/unix"

func renameLegacyExclusive(source, archive int, name string) error {
	return unix.Renameat2(source, name, archive, name, unix.RENAME_NOREPLACE)
}
