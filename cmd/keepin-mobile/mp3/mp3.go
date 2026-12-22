// Package mp3 converts a recording to MP3 on the phone: Android's own
// decoder reads it, and LAME writes the MP3. Keepin for Windows does this
// with FFmpeg, which the app does not carry.
//
// LAME is not in the repository. The fetch command (cmd/keepin-mobile/fetch)
// compiles its published source into lame_android_<arch>.syso here, which the
// Go linker adds by itself. A build without it, or for another system, works
// without MP3.
package mp3

import "errors"

// ErrMedia marks a recording that Android or LAME could not convert.
var ErrMedia = errors.New("mp3: the recording could not be converted")
