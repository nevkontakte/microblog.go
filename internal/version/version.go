// Translated from app/utils/version.py.

// Package version gives the commit of the running binary.
package version

import "runtime/debug"

// GetVersionCommit returns the first 8 characters of the commit that the Go
// toolchain recorded in the binary. It returns "dev" when the build has no VCS data.
func GetVersionCommit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && s.Value != "" {
			return s.Value[:min(8, len(s.Value))]
		}
	}
	return "dev"
}

// PORT STATUS: confidence=high todos=0
