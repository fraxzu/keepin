package ytdlp

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/planner"
)

func hls(id string, w, h int, extra string) string {
	return fmt.Sprintf(`{"format_id":"%s","url":"https://manifest.googlevideo.com/api/manifest/hls_playlist/expire/1/itag/%[1]s/sgoap/clen%%3D7622980%%3Bdur%%3D470.970%%3Bgir%%3Dyes%%3Bitag%%3D140%%3Blmt%%3D17966/sgovp/clen%%3D18106737%%3Bdur%%3D470.899%%3Bgir%%3Dyes%%3Bitag%%3D298%%3Blmt%%3D17967/playlist/index.m3u8","protocol":"m3u8_native","ext":"mp4","vcodec":"avc1.640020","acodec":"mp4a.40.2","width":%d,"height":%d,"fps":60,"tbr":984.7%s}`, id, w, h, extra)
}

// What the phone was given for a video of 1080p (25 December 2026): one
// file of 360p, and the higher qualities as playlists.
func TestYouTubePlaylistsAreOffered(t *testing.T) {
	c := newCDN(t)
	page := "https://www.youtube.com/watch?v=CzDOmIjpkFE"
	json := func(formats ...string) string {
		return `{"id":"CzDOmIjpkFE","extractor_key":"Youtube","title":"v","duration":471,"webpage_url":"` + page + `","formats":[` + strings.Join(formats, ",") + `]}`
	}
	file := `{"format_id":"18","url":"https://rr5.googlevideo.com/v?lmt=1","protocol":"https","ext":"mp4","vcodec":"avc1.42001E","acodec":"mp4a.40.2","width":640,"height":360,"fps":30,"filesize":8272398}`
	r := &fakeRunner{json: map[string]string{page: json(file, hls("300", 1280, 720, ""), hls("301", 1920, 1080, ""),
		`{"format_id":"311","url":"https://manifest.googlevideo.com/x","protocol":"m3u8_native","ext":"mp4","vcodec":"avc1.640020","acodec":"none","width":1280,"height":720}`,
		strings.Replace(hls("96", 2560, 1440, ""), "sgovp", "other", 1))}}
	m, err := client(r, c, components.YtDlp).Fetch(context.Background(), parse(t, page))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Streams) != 3 {
		t.Fatalf("%d streams", len(m.Streams))
	}
	s := m.Streams[1]
	if s.Playlist == nil || s.Playlist.Size != 25729717 || s.Playlist.Video != 470899*time.Millisecond || s.Playlist.Audio != 470970*time.Millisecond ||
		s.Identity != "hls-298.17967-140.17966" || s.Size != 0 || s.Fetcher != "" {
		t.Errorf("%+v %+v", s, s.Playlist)
	}
	var got []int
	for _, o := range planner.Options(m) {
		if o.Kind == planner.Video {
			got = append(got, o.Class)
		}
	}
	if fmt.Sprint(got) != "[1080 720 360]" {
		t.Errorf("offered %v", got)
	}

	// Of several languages, the video's own.
	r.json[page] = json(hls("300-0", 1280, 720, `,"language_preference":-1`), hls("300-1", 1280, 720, `,"language_preference":10`), file)
	if m, err = client(r, c, components.YtDlp).Fetch(context.Background(), parse(t, page)); err != nil {
		t.Fatal(err)
	}
	if len(m.Streams) != 2 || m.Streams[0].ID != "300-1" || m.Streams[1].ID != "18" {
		t.Errorf("languages: %+v", m.Streams)
	}
}
