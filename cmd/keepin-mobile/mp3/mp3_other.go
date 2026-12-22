//go:build !android || !cgo

package mp3

import (
	"context"
	"errors"
)

// Available reports whether this build converts to MP3.
func Available() bool { return false }

// Convert is there on Android only.
func Convert(context.Context, string, string, func(us int64)) error { return errors.ErrUnsupported }
