//go:build !windows

package main

import "time"

var processStart = time.Now()

// sinceProcessStart approximates the time since the process started.
func sinceProcessStart() time.Duration { return time.Since(processStart) }
