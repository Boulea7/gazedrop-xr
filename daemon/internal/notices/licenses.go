// Package notices contains the licenses distributed with the companion and CLI.
package notices

import _ "embed"

//go:embed LICENSES.txt
var Licenses string
