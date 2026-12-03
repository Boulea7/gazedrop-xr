//go:build !darwin && !linux

package capsule

import (
	"errors"
	"os"
)

var errLegacyPlatform = errors.New("legacy inbox migration requires macOS or Linux")

func openLegacyFolders(string) (*os.File, *os.File, error) { return nil, nil, errLegacyPlatform }
func readLegacyFile(*os.File, string) ([]byte, error)      { return nil, errLegacyPlatform }
func moveLegacyFile(*os.File, *os.File, string) error      { return errLegacyPlatform }
