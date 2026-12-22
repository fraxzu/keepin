//go:build cgo

package mp3

/*
#cgo CFLAGS: -O2
#cgo LDFLAGS: -lmediandk -lm
#include <stdlib.h>
#include "convert_android.h"
*/
import "C"

import (
	"context"
	"fmt"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Available reports whether this build converts to MP3.
func Available() bool { return C.keepin_mp3_available() != 0 }

// Convert writes the first sound track of the file at in as an MP3 to out,
// in LAME's variable bitrate V2 as FFmpeg does on Windows. progress hears
// how much of the recording, in microseconds, is done. When ctx ends first,
// it stops within moments and returns ctx's error.
func Convert(ctx context.Context, in, out string, progress func(us int64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cin, cout := C.CString(in), C.CString(out)
	defer C.free(unsafe.Pointer(cin))
	defer C.free(unsafe.Pointer(cout))
	st := (*C.keepin_mp3_state)(C.calloc(1, C.sizeof_keepin_mp3_state))
	defer C.free(unsafe.Pointer(st))
	us, stop := (*int64)(unsafe.Pointer(&st.us)), (*int32)(unsafe.Pointer(&st.stop))

	done := make(chan C.int, 1)
	go func() { done <- C.keepin_mp3(cin, cout, st) }()
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	quit := ctx.Done()
	for {
		select {
		case <-quit:
			atomic.StoreInt32(stop, 1)
			quit = nil // and wait: C still writes to st and out
		case <-tick.C:
			progress(atomic.LoadInt64(us))
		case code := <-done:
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case code == C.KEEPIN_MP3_OK:
				return nil
			case code == C.KEEPIN_MP3_WRITE:
				return fmt.Errorf("mp3: writing: %w", syscall.Errno(st.err))
			}
			return fmt.Errorf("%w: %s (%d)", ErrMedia, C.GoString(&st.why[0]), int(st.err))
		}
	}
}
