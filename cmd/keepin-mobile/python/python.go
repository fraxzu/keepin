// Package python is the Python the Android app carries to run yt-dlp, which
// reads the platforms Keepin has no reader of its own for. Android runs only
// programs that came with the app, so Python and its modules ship as native
// libraries, and yt-dlp, which is Python code, as an asset.
//
// The fetch command downloads them before mygo build. An APK built without them, or
// for another processor, works without those platforms.
package python

// Runtime is what the installed app holds of Python.
//
//mygo:native
type Runtime interface {
	// Libraries is the folder the installer extracted the native libraries to.
	Libraries() (string, error)
	// Unpack readies the Python code of this version of the app and returns
	// its folder. It is quick once done.
	Unpack() (string, error)
}
