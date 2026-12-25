// Package integration holds Keepin's tests against the real world: the
// components installed from their real publishers, FFmpeg's MP3 encoder,
// and public sample posts of each platform read through yt-dlp. They need
// the network and run only when KEEPIN_INTEGRATION_DIR names a folder
// that keeps the installed components between runs:
//
//	KEEPIN_INTEGRATION_DIR=C:\tmp\keepin-it go test -v -count=1 ./internal/integration
//
// Downloaded media go to the test's temporary folder and are deleted
// after the test; nothing is committed.
//
// held_windows_test.go needs none of that: it runs on any Windows, against
// files another program holds open.
package integration
