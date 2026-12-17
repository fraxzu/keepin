// Regression tests written by GPT Codex in the independent re-review of
// Phase 1 Revision 1 (17 December 2026), kept as delivered.
// R2-01: presentation end of H.264 with B-frames, progressive and fragmented.

package mp4mux

import (
	"context"
	"fmt"
	"github.com/Eyevinn/mp4ff/mp4"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4test"
	"path/filepath"
	"testing"
	"time"
)

// Five decoded frames are displayed in order 0,2,3,1,4. Their PTS after the
// edit, sorted, are 0,40,80,120,160 ms. The 80 ms edit is reorder delay.
func TestReviewPresentationEnd(t *testing.T) {
	for _, fragmented := range []bool{false, true} {
		for _, seconds := range []int{1, 30, 240} {
			t.Run(fmt.Sprintf("fragmented=%v/%ds", fragmented, seconds), func(t *testing.T) {
				dir := t.TempDir()
				src := filepath.Join(dir, "input.mp4")
				dst := filepath.Join(dir, "result.mp4")
				v := mp4test.Track{Video: true, Timescale: 90000, Samples: seconds * 25, Dur: 3600, SampleSize: 100, GOP: 100, PerFragment: 100,
					CtoPattern: []int32{7200, 14400, 3600, 3600, 7200},
					Edits:      []mp4.ElstEntry{{SegmentDuration: uint64(seconds * 1000), MediaTime: 7200, MediaRateInteger: 1}}}
				var err error
				if fragmented {
					err = mp4test.WriteFragmented(src, v)
				} else {
					err = mp4test.WriteProgressive(src, false, v)
				}
				if err != nil {
					t.Fatal(err)
				}
				_, err = Mux(context.Background(), []string{src}, dst, Options{Video: true})
				if err != nil {
					t.Fatal(err)
				}
				rep, err := mp4check.File(dst, mp4check.Expect{Video: true})
				if err != nil {
					t.Fatal(err)
				}
				want := time.Duration(seconds) * time.Second
				if (rep.Video().Duration - want).Abs() > time.Millisecond {
					t.Fatalf("display duration %v, want %v; %d samples", rep.Video().Duration, want, rep.Video().Samples)
				}
			})
		}
	}
}
