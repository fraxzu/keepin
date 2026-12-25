package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Eyevinn/mp4ff/mp4"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/platform/ytdlp"
)

// Ten seconds of picture and nine of sound, which begins on lateSound a
// second after the picture.
var (
	picture   = mp4test.Track{Video: true, Timescale: 12800, Samples: 250, Dur: 512, GOP: 25, SampleSize: 300, PerFragment: 25}
	sound     = mp4test.Track{Timescale: 44100, Samples: 387, Dur: 1024, SampleSize: 200, PerFragment: 43, Mark: 1}
	lateSound = func() mp4test.Track {
		t := sound
		t.Edits = []mp4.ElstEntry{{SegmentDuration: 1000, MediaTime: -1, MediaRateInteger: 1}, {SegmentDuration: 8986, MediaRateInteger: 1}}
		return t
	}()
	shortSound = func() mp4test.Track {
		t := sound
		t.Samples = 78 // 1.811 s
		return t
	}()
)

// bFrames is a picture as x264 writes it: every fourth frame a P frame, the
// ones between presented in another order than decoded, and all of them two
// frames late, which the edit list takes back.
func bFrames(samples int, dur uint32) mp4test.Track {
	t := mp4test.Track{Video: true, Timescale: 12800, Samples: samples, Dur: dur, GOP: samples, SampleSize: 300}
	t.CtoPattern = []int32{2 * int32(dur)}
	for len(t.CtoPattern) < samples {
		for _, n := range []int32{5, 2, 0, 1} {
			t.CtoPattern = append(t.CtoPattern, n*int32(dur))
		}
	}
	t.Edits = []mp4.ElstEntry{{SegmentDuration: uint64(samples) * uint64(dur) * 1000 / 12800, MediaTime: 2 * int64(dur), MediaRateInteger: 1}}
	return t
}

type postReader struct {
	url, route string
	hc         *http.Client
}

func (r postReader) Fetch(ctx context.Context, l link.Link) (*platform.Media, error) {
	return ytdlp.FromPost(ctx, r.hc, l, ytdlp.Post{ID: "1", Title: "Klip", Duration: 10 * time.Second,
		Files: []ytdlp.File{{ID: "hd", URL: r.url}}}, r.route)
}

// muxedRoutes looks a one-file post up over every route that has them.
var muxedRoutes = map[string]func(t *testing.T, srv *httptest.Server, size int) (*Engine, string){
	"tikwm": func(_ *testing.T, srv *httptest.Server, _ int) (*Engine, string) {
		return readerEngine(srv, link.TikTok, "tikwm"), tiktokPage
	},
	"facebook": func(_ *testing.T, srv *httptest.Server, _ int) (*Engine, string) {
		return readerEngine(srv, link.Facebook, ""), "https://www.facebook.com/cnn/videos/1015/"
	},
	"yt-dlp in the app": func(_ *testing.T, srv *httptest.Server, _ int) (*Engine, string) {
		return readerEngine(srv, link.Instagram, ytdlp.Route), "https://www.instagram.com/reel/AbC12/"
	},
	"yt-dlp transfers": func(t *testing.T, srv *httptest.Server, size int) (*Engine, string) {
		js := fmt.Sprintf(`{"_type":"video","id":"7059698374567611694","title":"Klip","webpage_url":"%s","duration":10,
"formats":[{"format_id":"h264","url":"%s/clip.mp4","protocol":"https","ext":"mp4","vcodec":"h264","acodec":"aac","width":576,"height":1024,"filesize":%d}]}`,
			tiktokPage, srv.URL, size)
		return ytdlpEngine(t, &fakeTools{ytdlp: map[string]string{tiktokPage: js}}, srv, tools{components.YtDlp: true}), tiktokPage
	},
}

func readerEngine(srv *httptest.Server, p link.Platform, route string) *Engine {
	e := New(portableStorage{})
	e.Downloader.HTTP = srv.Client()
	e.Readers = map[link.Platform]Reader{p: postReader{srv.URL + "/clip.mp4", route, srv.Client()}}
	return e
}

func progressive(t *testing.T, tracks ...mp4test.Track) []byte {
	t.Helper()
	p := filepath.Join(t.TempDir(), "clip.mp4")
	if err := mp4test.WriteProgressive(p, false, tracks...); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// serveClip serves what clip holds at the moment.
func serveClip(t *testing.T, clip *atomic.Pointer[[]byte]) *httptest.Server {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "clip.mp4", time.Time{}, bytes.NewReader(*clip.Load()))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func near(d, want time.Duration) bool { return (d - want).Abs() < 100*time.Millisecond }

// A file whose sound and picture differ in length is saved as it is,
// whichever route found it.
func TestTracksOfDifferentLengthsAreSaved(t *testing.T) {
	long := sound
	long.Samples = 517 // 12 s
	for file, v := range map[string]struct {
		sound  mp4test.Track
		length time.Duration
	}{
		"shorter sound": {sound, 8986 * time.Millisecond},
		"longer sound":  {long, 12005 * time.Millisecond},
		"later sound":   {lateSound, 9986 * time.Millisecond},
	} {
		b := progressive(t, picture, v.sound)
		var clip atomic.Pointer[[]byte]
		clip.Store(&b)
		srv := serveClip(t, &clip)
		for route, open := range muxedRoutes {
			t.Run(route+"/"+file, func(t *testing.T) {
				e, page := open(t, srv, len(b))
				lk, err := e.Lookup(context.Background(), page)
				if err != nil {
					t.Fatal(err)
				}
				saveAll(t, e, lk, 10*time.Second, v.length)
			})
		}
	}
}

// saveAll saves every MP4 and M4A of lk; the tracks must have these lengths.
func saveAll(t *testing.T, e *Engine, lk *Lookup, video, audio time.Duration) {
	t.Helper()
	for _, opt := range lk.Options {
		if opt.Container == planner.MP3 {
			continue
		}
		res, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: t.TempDir()}, nil)
		if err != nil {
			t.Errorf("%s: %v", opt.ID, err)
			continue
		}
		if a := res.MP4.Audio(); a != nil && !near(a.Duration, audio) || a == nil && audio > 0 {
			t.Errorf("%s: the sound is %+v", opt.ID, a)
		}
		if opt.Kind == planner.Video && !near(res.MP4.Video().Duration, video) {
			t.Errorf("%s: the picture lasts %v", opt.ID, res.MP4.Video().Duration)
		}
	}
}

// Frames presented in another order than decoded end after the media's own
// length: a short clip, held to one frame, and one of few frames a second
// are saved all the same.
func TestReorderedFramesAreSaved(t *testing.T) {
	plain := bFrames(45, 512)
	plain.Edits = nil
	for file, v := range map[string]struct {
		tracks       []mp4test.Track
		video, audio time.Duration
	}{
		"short":              {[]mp4test.Track{bFrames(45, 512), shortSound}, 1800 * time.Millisecond, 1811 * time.Millisecond},
		"short, no edits":    {[]mp4test.Track{plain, shortSound}, 1880 * time.Millisecond, 1811 * time.Millisecond},
		"three frames a sec": {[]mp4test.Track{bFrames(61, 4267), sound}, 20334 * time.Millisecond, 8986 * time.Millisecond},
	} {
		b := progressive(t, v.tracks...)
		var clip atomic.Pointer[[]byte]
		clip.Store(&b)
		srv := serveClip(t, &clip)
		for route, open := range muxedRoutes {
			t.Run(route+"/"+file, func(t *testing.T) {
				e, page := open(t, srv, len(b))
				lk, err := e.Lookup(context.Background(), page)
				if err != nil {
					t.Fatal(err)
				}
				saveAll(t, e, lk, v.video, v.audio)
			})
		}
	}
}

// A file that holds less than it says, or that ended early, is refused on
// each of those routes and leaves nothing.
func TestCutOrDamagedMuxedSourceIsRefused(t *testing.T) {
	t.Run("long", func(t *testing.T) { refuseCutOrDamaged(t, progressive(t, picture, sound)) })
	t.Run("short with B-frames", func(t *testing.T) { refuseCutOrDamaged(t, progressive(t, bFrames(45, 512), shortSound)) })
}

func refuseCutOrDamaged(t *testing.T, whole []byte) {
	cut := whole[:len(whole)*6/10]
	// The sound's header tells twice the samples the file has.
	damaged := bytes.Clone(whole)
	at := bytes.LastIndex(damaged, []byte("mdhd")) + 20
	binary.BigEndian.PutUint32(damaged[at:], 2*binary.BigEndian.Uint32(damaged[at:]))

	for name, v := range map[string]struct{ found, served []byte }{
		"cut":                  {cut, cut},
		"cut after the lookup": {whole, cut},
		"damaged":              {damaged, damaged},
	} {
		var clip atomic.Pointer[[]byte]
		srv := serveClip(t, &clip)
		for route, open := range muxedRoutes {
			t.Run(route+"/"+name, func(t *testing.T) {
				clip.Store(&v.found)
				e, page := open(t, srv, len(v.found))
				lk, err := e.Lookup(context.Background(), page)
				if err != nil {
					t.Fatal(err)
				}
				clip.Store(&v.served)
				for _, opt := range lk.Options {
					if opt.Container == planner.MP3 {
						continue
					}
					dir := t.TempDir()
					if _, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: dir}, nil); err == nil {
						t.Errorf("%s was saved", opt.ID)
					} else if c := apperr.CodeOf(err); c != apperr.MediaInvalid && c != apperr.RestartNeeded && name != "cut after the lookup" {
						t.Errorf("%s: %v", opt.ID, err)
					}
					if left, _ := os.ReadDir(dir); len(left) != 0 {
						t.Errorf("%s left %v", opt.ID, left)
					}
				}
			})
		}
	}
}

// YouTube states the length of each of its streams: they may differ, and
// each is held to its own.
func TestYouTubeTracksOfDifferentLengths(t *testing.T) {
	f := newFake(t)
	for itag, tr := range map[string]mp4test.Track{"137": picture, "140": sound} {
		p := filepath.Join(t.TempDir(), itag)
		if err := mp4test.WriteFragmented(p, tr); err != nil {
			t.Fatal(err)
		}
		f.files[itag], _ = os.ReadFile(p)
	}
	f.durations["137"] = 10000
	for stated, saved := range map[int]bool{8986: true, 10000: false} {
		f.durations["140"] = stated
		e := newEngine(f)
		lk, err := e.Lookup(context.Background(), "https://youtu.be/"+videoID)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"v1080-h264", "a-m4a"} {
			opt, ok := planner.Find(lk.Options, id)
			if !ok {
				t.Fatalf("no %s in %+v", id, lk.Options)
			}
			_, err := e.Run(context.Background(), Job{Media: lk.Media, Option: opt, Dir: t.TempDir()}, nil)
			if saved && err != nil {
				t.Errorf("%s: %v", id, err)
			}
			if !saved && (!apperr.Is(err, apperr.MediaInvalid) || !strings.Contains(err.Error(), "audio track lasts")) {
				t.Errorf("%s with a second of sound missing: %v", id, err)
			}
		}
	}
}
