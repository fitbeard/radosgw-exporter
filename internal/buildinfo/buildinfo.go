// Package buildinfo holds build-time version metadata injected via -ldflags.
package buildinfo

import (
	"fmt"
	"runtime"
)

// Populated at build time via -ldflags.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// GoVersion returns the Go toolchain version used to compile the binary.
func GoVersion() string {
	return runtime.Version()
}

// String returns a human-readable build summary for --version.
func String() string {
	return fmt.Sprintf("radosgw-exporter %s (commit=%s, date=%s, go=%s)", Version, Commit, Date, GoVersion())
}
