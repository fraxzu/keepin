package planner

import (
	"net/http"

	"keepin.my.id/desktop/internal/platform"
)

// watchClass is the largest class streamed before a download: enough for a
// look, and light on a phone's data.
const watchClass = 720

// Watch returns where the system's player can stream m, whose options are
// opts, before it is saved: the platform's own address for it, or a file
// with picture and sound in H.264. "" means there is none; a source with
// separate files plays only once it is saved. The header is what the server
// asks for.
func Watch(m *platform.Media, opts []Option) (string, http.Header) {
	if m.Watch != "" {
		return m.Watch, nil
	}
	var best *Option
	for i := range opts {
		o := &opts[i]
		if o.Kind != Video || len(o.Streams) != 1 || o.NoAudio || !PlaysEverywhere(o.VideoCodec) {
			continue
		}
		// yt-dlp's own transfers and playlists are not one address.
		if s := o.Streams[0]; s.Fetcher != "" || s.Playlist != nil {
			continue
		}
		small := o.Class <= watchClass
		if best == nil || small && (best.Class > watchClass || o.Class > best.Class) || !small && o.Class < best.Class {
			best = o
		}
	}
	if best == nil {
		return "", nil
	}
	return best.Streams[0].URL, best.Streams[0].Header
}

// Plain reports a header a player's own would do for: it names no page the
// request comes from and carries nothing that opens the file.
func Plain(h http.Header) bool {
	return h.Get("Referer") == "" && h.Get("Cookie") == "" && h.Get("Origin") == "" && h.Get("Authorization") == ""
}
