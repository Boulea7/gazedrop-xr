//go:build darwin || linux

package capsule

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

func privateLegacyDir(file *os.File) bool {
	var st unix.Stat_t
	return unix.Fstat(int(file.Fd()), &st) == nil && st.Uid == uint32(os.Geteuid()) &&
		st.Mode&unix.S_IFMT == unix.S_IFDIR && st.Mode&07777 == 0700
}

func legacyDirAt(fd int, name string) (*os.File, error) {
	dir, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(dir), name), nil
}

// Walk each component without following links. Descriptor-relative operations below keep
// all subsequent reads and the eventual rename inside these same private directories.
func openLegacyFolders(path string) (root, rejected *os.File, err error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, nil, errors.New("expected a canonical absolute path")
	}
	root, err = os.Open("/")
	if err != nil {
		return nil, nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		next, openErr := legacyDirAt(int(root.Fd()), part)
		root.Close()
		if openErr != nil {
			return nil, nil, openErr
		}
		root = next
	}
	if !privateLegacyDir(root) {
		root.Close()
		return nil, nil, errors.New("insecure legacy directory")
	}
	fd := int(root.Fd())
	if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		root.Close()
		return nil, nil, err
	}
	if err = unix.Mkdirat(fd, "rejected", 0700); err != nil && !errors.Is(err, unix.EEXIST) {
		root.Close()
		return nil, nil, err
	}
	rejected, err = legacyDirAt(fd, "rejected")
	if err != nil {
		root.Close()
		return nil, nil, err
	}
	if !privateLegacyDir(rejected) {
		root.Close()
		rejected.Close()
		return nil, nil, errors.New("insecure rejection directory")
	}
	return root, rejected, nil
}

func readLegacyFile(dir *os.File, name string) ([]byte, error) {
	if !privateLegacyDir(dir) || !legacyInboxName.MatchString(name) {
		return nil, errors.New("unsafe legacy inbox path")
	}
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var st unix.Stat_t
	// Legacy capsules were limited to 2 MiB before envelope encoding.
	const maxSize = 4 << 20
	if err = unix.Fstat(fd, &st); err != nil || st.Uid != uint32(os.Geteuid()) || st.Nlink != 1 ||
		st.Mode&unix.S_IFMT != unix.S_IFREG || (st.Mode&07777 != 0600 && st.Mode&07777 != 0400) ||
		st.Size <= 0 || st.Size > maxSize {
		return nil, errors.New("legacy entry must be a private regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil || int64(len(data)) != st.Size {
		return nil, errors.New("could not read complete legacy entry")
	}
	return data, nil
}

func moveLegacyFile(root, rejected *os.File, name string) error {
	if !privateLegacyDir(root) || !privateLegacyDir(rejected) || !legacyInboxName.MatchString(name) {
		return errors.New("insecure legacy archive")
	}
	// The archive directory must still be linked under the original private root.
	current, err := legacyDirAt(int(root.Fd()), "rejected")
	if err != nil {
		return err
	}
	defer current.Close()
	want, err := rejected.Stat()
	if err != nil {
		return err
	}
	got, err := current.Stat()
	if err != nil || !os.SameFile(want, got) {
		return errors.New("rejection directory changed")
	}
	return renameLegacyExclusive(int(root.Fd()), int(rejected.Fd()), name)
}
