package watch

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/media/mp4test"
	"keepin.my.id/desktop/internal/media/mpegts"
	"keepin.my.id/desktop/internal/media/mpegts/tstest"
)

const master = `#EXTM3U
#EXT-X-MEDIA:URI="low.m3u8",TYPE=AUDIO,GROUP-ID="233",NAME="Default",DEFAULT=YES
#EXT-X-MEDIA:URI="dub.m3u8",TYPE=AUDIO,GROUP-ID="234",NAME="Dub",DEFAULT=NO
#EXT-X-MEDIA:URI="sound.m3u8",TYPE=AUDIO,GROUP-ID="234",NAME="Default",DEFAULT=YES
#EXT-X-STREAM-INF:BANDWIDTH=1,CODECS="avc1.4D400C,mp4a.40.2",RESOLUTION=426x240,AUDIO="234"
small.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2,CODECS="avc1.64001F,mp4a.40.2",RESOLUTION=1280x720,AUDIO="234"
picture.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2,CODECS="vp09.00.10.08,mp4a.40.2",RESOLUTION=1280x720,AUDIO="234"
vp9.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=3,CODECS="avc1.640028,mp4a.40.2",RESOLUTION=1920x1080,AUDIO="234"
big.m3u8
`

var video = tstest.Video{Segments: 3, PerSegment: 60, Start: 1<<33 - 200000}

func list(ext string, n int) string {
	out := "#EXTM3U\n#EXT-X-TARGETDURATION:2\n"
	for i := range n {
		out += fmt.Sprintf("#EXTINF:2.000,\n%d.%s\n", i, ext)
	}
	return out + "#EXT-X-ENDLIST\n"
}

// source is a server with files, by path.
func source(t *testing.T, files map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := files[strings.TrimPrefix(r.URL.Path, "/")]; ok {
			io.WriteString(w, b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func files() map[string]string {
	f := map[string]string{"master": master, "picture.m3u8": list("ts", video.Segments), "sound.m3u8": list("aac", video.Segments)}
	for i := range video.Segments {
		p, s := video.Apart(i)
		f[fmt.Sprintf("%d.ts", i)], f[fmt.Sprintf("%d.aac", i)] = string(p), string(s)
	}
	return f
}

func get(t *testing.T, address string) (int, []byte) {
	t.Helper()
	res, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, b
}

// What the relay serves holds every picture and sound frame, unchanged and
// at its time, also where the clock wraps.
func TestServesBothTracksAsOne(t *testing.T) {
	r, err := Open(context.Background(), http.DefaultClient, source(t, files()).URL+"/master")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !strings.HasPrefix(r.URL(), "http://127.0.0.1:") {
		t.Fatal("serves at", r.URL())
	}
	code, playlist := get(t, r.URL())
	if code != 200 || strings.Count(string(playlist), "#EXTINF:2.000000,") != video.Segments || !strings.Contains(string(playlist), "#EXT-X-ENDLIST") {
		t.Fatalf("%d %s", code, playlist)
	}
	base := strings.TrimSuffix(r.URL(), "video.m3u8")
	var file []byte
	var st mpegts.State
	length := time.Duration(video.Segments*video.PerSegment) * time.Second / 30
	for i := range video.Segments {
		code, segment := get(t, fmt.Sprintf("%s%d.ts", base, i))
		if code != 200 || len(segment)%packet != 0 {
			t.Fatal("segment", i, code, len(segment))
		}
		// The sound lies among the pictures, not after them.
		if at := bytes.Index(segment, []byte{0x47, 0x41, 0xa0}); at < 0 || at > len(segment)/4 {
			t.Errorf("segment %d: the sound starts at %d of %d", i, at, len(segment))
		}
		b, next, err := st.Append(segment, mpegts.Lengths{Video: length, Audio: length})
		if err != nil {
			t.Fatal(i, err)
		}
		file, st = append(file, b...), next
	}
	src, out := filepath.Join(t.TempDir(), "a.mp4"), filepath.Join(t.TempDir(), "b.mp4")
	if err := os.WriteFile(src, file, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mp4mux.Mux(context.Background(), []string{src}, out, mp4mux.Options{Video: true, Audio: true}); err != nil {
		t.Fatal(err)
	}
	tracks, err := mp4test.ReadTracks(out)
	if err != nil || len(tracks) != 2 {
		t.Fatal(len(tracks), err)
	}
	for _, track := range tracks {
		n := len(track.Samples)
		want := video.Segments * video.PerSegment
		if track.Handler == "soun" {
			want = video.Sounds(video.Segments)
			for i, s := range track.Samples {
				if !bytes.Equal(s.Data, video.Sound(i)) {
					t.Fatalf("sound frame %d differs", i)
				}
			}
		}
		if n != want {
			t.Errorf("%s: %d frames, want %d", track.Handler, n, want)
		}
	}
}

func TestAnswersOnlyThePlayer(t *testing.T) {
	r, err := Open(context.Background(), http.DefaultClient, source(t, files()).URL+"/master")
	if err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSuffix(r.URL(), "video.m3u8")
	root := base[:strings.LastIndex(strings.TrimSuffix(base, "/"), "/")+1]
	for _, address := range []string{root, root + "video.m3u8", root + strings.Repeat("0", 32) + "/video.m3u8", base, base + "3.ts", base + "-1.ts", base + "x.ts", base + "../0.ts"} {
		if code, _ := get(t, address); code != http.StatusNotFound {
			t.Errorf("%s answered %d", strings.TrimPrefix(address, root), code)
		}
	}
	// A page in a browser that has its own name lead here is not answered.
	req, _ := http.NewRequest(http.MethodGet, r.URL(), nil)
	req.Host = "evil.example"
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusNotFound {
		t.Error("another host name:", res, err)
	}
	r.Close()
	if _, err := http.Get(r.URL()); err == nil {
		t.Error("still answers after Close")
	}
}

func TestRefusesWhatItCannotJoin(t *testing.T) {
	for name, edit := range map[string]func(map[string]string){
		"no H.264":        func(f map[string]string) { f["master"] = strings.ReplaceAll(master, "avc1", "hvc1") },
		"no sound":        func(f map[string]string) { f["master"] = strings.ReplaceAll(master, `GROUP-ID="234"`, `GROUP-ID="9"`) },
		"not a playlist":  func(f map[string]string) { f["master"] = "<html>" },
		"cut differently": func(f map[string]string) { f["sound.m3u8"] = list("aac", 2) },
		"live":            func(f map[string]string) { f["sound.m3u8"] = strings.ReplaceAll(f["sound.m3u8"], "#EXT-X-ENDLIST", "") },
		"encrypted": func(f map[string]string) {
			f["picture.m3u8"] = strings.Replace(f["picture.m3u8"], "#EXTINF", "#EXT-X-KEY:METHOD=AES-128\n#EXTINF", 1)
		},
		"gone":           func(f map[string]string) { delete(f, "picture.m3u8") },
		"a file address": func(f map[string]string) { f["master"] = strings.Replace(master, "picture.m3u8", "file:///c:/x", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			f := files()
			edit(f)
			if r, err := Open(context.Background(), http.DefaultClient, source(t, f).URL+"/master"); err == nil {
				r.Close()
				t.Error("opened")
			}
		})
	}
}

// A damaged segment is an error to the player, never a crash.
func TestDamagedSegments(t *testing.T) {
	p, s := video.Apart(0)
	for n := range 400 {
		join(p[:len(p)*n/400], s)
		join(p, s[:len(s)*n/400])
		q := bytes.Clone(p)
		q[n] ^= 0xff
		join(q, s)
		z := bytes.Clone(s)
		z[n%len(z)] ^= 0xff
		join(p, z)
	}
	if _, err := join(p, nil); err == nil {
		t.Error("joined without sound")
	}
}
