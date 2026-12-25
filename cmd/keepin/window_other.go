//go:build !windows

package main

// maximizedAt is only needed on Windows, Keepin's desktop target.
func maximizedAt(uintptr) (maximizedPlace, bool) { return maximizedPlace{}, false }
