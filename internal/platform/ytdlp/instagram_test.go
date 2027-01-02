package ytdlp

import (
	"context"
	"slices"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

const (
	igPost = "https://www.instagram.com/p/Cabc123/"
	// The addresses of one picture, cut down, in the order yt-dlp gives them:
	// by their text, as it knows no sizes.
	igPicture = `"thumbnails":[
{"url":"https://instagram.fcgk1-1.fna.fbcdn.net/v/NAME.jpg?stp=c0.135.1080.1080a_dst-jpg_e35_s1080x1080_tt6"},
{"url":"https://instagram.fcgk1-1.fna.fbcdn.net/v/NAME.jpg?stp=dst-jpg_e35_p720x720_tt6"},
{"url":"https://instagram.fcgk1-1.fna.fbcdn.net/v/NAME.jpg?stp=dst-jpg_e35_tt6"},
{"url":"https://evil.example/NAME.jpg"},
{"url":"https://instagram.fcgk1-1.fna.fbcdn.net/v/NAME.jpg?stp=dst-jpg_e35_p240x240_tt6"}],"formats":[]`
)

func picture(name string) string { return strings.ReplaceAll(igPicture, "NAME", name) }

// A post without a video is saved as its pictures, each whole and at its
// largest.
func TestInstagramPictures(t *testing.T) {
	head := `"id":"Cabc123","uploader":"Some One","webpage_url":"` + igPost + `"`
	for name, tc := range map[string]struct {
		json  string
		files []string
	}{
		"several": {`{"_type":"playlist",` + head + `,"title":"Post by someone","entries":[{` + picture("one") + `},{` + picture("two") + `}]}`,
			[]string{"one", "two"}},
		"one": {`{"_type":"video",` + head + `,"title":"Video by someone",` + picture("one") + `}`, []string{"one"}},
	} {
		r := &fakeRunner{json: map[string]string{igPost: tc.json}}
		m, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, igPost))
		if err != nil {
			t.Fatal(name, err)
		}
		if m.ID != "Cabc123" || m.Title != "Post by someone" || m.Author != "Some One" || m.Route != Route || m.Photos() != len(tc.files) {
			t.Fatalf("%s: %+v", name, m)
		}
		for i, s := range m.Streams {
			want := "https://instagram.fcgk1-1.fna.fbcdn.net/v/" + tc.files[i] + ".jpg?stp=dst-jpg_e35_tt6"
			if s.URL != want || s.Container != platform.Picture || s.Fetcher != "" {
				t.Errorf("%s: %+v", name, s)
			}
		}
		if opts := planner.Options(m); len(opts) != 1 || opts[0].Kind != planner.Photo {
			t.Errorf("%s: %+v", name, opts)
		}
		if !slices.Contains(r.calls[0].Args, "--ignore-no-formats-error") {
			t.Errorf("args %v", r.calls[0].Args)
		}
	}
}

// A video whose formats were not read is not saved as its cover, and a post
// with a picture that cannot be read is not saved in part.
func TestInstagramWithoutPictures(t *testing.T) {
	head := `"id":"Cabc123","webpage_url":"` + igPost + `"`
	for name, json := range map[string]string{
		"a video":       `{` + head + `,"duration":6,` + picture("one") + `}`,
		"one unread":    `{"_type":"playlist",` + head + `,"entries":[{` + picture("one") + `},{"formats":[]}]}`,
		"another":       `{` + head + `,"thumbnails":[{"url":"https://evil.example/one.jpg"}],"formats":[]}`,
		"led elsewhere": `{"id":"x","webpage_url":"https://www.tiktok.com/@a/video/1",` + picture("one") + `}`,
	} {
		r := &fakeRunner{json: map[string]string{igPost: json}}
		m, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, igPost))
		if err == nil {
			t.Errorf("%s: %+v", name, m)
		}
	}
}

// Only Instagram is told to answer for a post without formats.
func TestKeepPicturesIsInstagramsOwn(t *testing.T) {
	page := "https://www.tiktok.com/@someone/video/7059698374567611694"
	r := &fakeRunner{json: map[string]string{page: tiktokJSON}}
	if _, err := client(r, nil, components.YtDlp).Fetch(context.Background(), parse(t, page)); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(r.calls[0].Args, "--ignore-no-formats-error") {
		t.Errorf("args %v", r.calls[0].Args)
	}
}
