//go:build windows

package main

import (
	"time"

	"golang.org/x/sys/windows"
)

// sinceProcessStart returns the time since Windows created this process.
func sinceProcessStart() time.Duration {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &creation, &exit, &kernel, &user); err != nil {
		return 0
	}
	return time.Since(time.Unix(0, creation.Nanoseconds()))
}
