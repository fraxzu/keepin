package fsutil

import "runtime/debug"

// slowdown scales time limits in tests: the race detector runs code
// several times slower. It is read from the build, since the core takes
// no build constraints (internal/archtest).
var slowdown = func() int64 {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "-race" && s.Value == "true" {
				return 10
			}
		}
	}
	return 1
}()
