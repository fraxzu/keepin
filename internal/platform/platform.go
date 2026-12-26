// Package platform holds the one result shape every platform adapter
// returns (PRD 7.2): the media's identity, what may be shown and stored, and
// the temporary source locations, which live in memory only.
package platform

import (
	"net/http"
	"time"
)

// Media describes one video as a platform presents it.
type Media struct {
	Platform string // "youtube"
	ID       string // platform media ID
	PageURL  string // public page URL, safe to store
	Title    string
	Author   string
	Duration time.Duration
	// Thumbnails, smallest first.
	Thumbnails []Thumbnail
	// Streams are the sources the platform offered. Their URLs are
	// temporary and signed: never log or persist them.
	Streams []Stream
	// FetchedAt and Expires bound the validity of the stream URLs.
	FetchedAt time.Time
	Expires   time.Time
	// Route is how the media was read: "" for Keepin's native route,
	// "yt-dlp" for yt-dlp.
	Route string
	// Watch is an address at which the system's player streams the whole
	// media, sound included, "" for none. As temporary as the streams' URLs.
	Watch string `json:"-"`
}

// Thumbnail is a preview image.
type Thumbnail struct {
	URL           string
	Width, Height int
}

// Best returns the largest thumbnail, or false when there is none.
func (m *Media) BestThumbnail() (Thumbnail, bool) {
	var best Thumbnail
	for _, t := range m.Thumbnails {
		if t.Width*t.Height >= best.Width*best.Height {
			best = t
		}
	}
	return best, best.URL != ""
}

// Stream is one downloadable source of a media: a video track, an audio
// track, or a file holding both.
type Stream struct {
	// ID identifies the stream within its media (YouTube's itag).
	ID       string
	URL      string // temporary, memory only
	Header   http.Header
	MimeType string
	// Container is "mp4" or "webm".
	Container string
	// VideoCodec and AudioCodec are the RFC 6381 codec strings, empty when
	// the stream has no such track.
	VideoCodec string
	AudioCodec string
	Width      int
	Height     int
	FPS        int
	// Bitrate in bits per second (average when known).
	Bitrate int64
	// Size in bytes, 0 when unknown.
	Size int64
	// Duration as the platform states it, 0 when unknown.
	Duration      time.Duration
	AudioChannels int
	SampleRate    int
	// AudioTrack is the audio track ID of a video with several (dubs),
	// AudioOriginal tells that this is the original track, AudioDubbed marks
	// dubbed/descriptive tracks so they never outrank neutral/original tracks,
	// AudioLanguagePref is the extractor's language preference (higher wins),
	// IsDrc marks dynamic-range-compressed (Stable Volume) audio, and
	// LoudnessDB is the source loudness metadata when reported (0 if absent).
	AudioTrack        string
	AudioOriginal     bool
	AudioDubbed       bool
	AudioLanguagePref int
	IsDrc             bool
	LoudnessDB        float64
	// Identity is a strong marker of the source version (YouTube's
	// lastModified), used to check that a refreshed URL serves the same
	// bytes.
	Identity string
	// Fragmented tells that the source is a fragmented MP4 (DASH).
	Fragmented bool
	// Unverified marks a stream whose own probe failed for a passing
	// reason while its source's metadata was complete: its codec, size and
	// dimensions are the source's word, not read from the file. A verified
	// stream of the same class is preferred, and the result is checked
	// after the download as always.
	Unverified bool
	// Fetcher is who transfers the stream: "" for Keepin's own transfer,
	// "yt-dlp" where only yt-dlp's client is served (TikTok's media
	// servers refuse other clients' connections).
	Fetcher string
	// DialNetwork, when set ("tcp4" or "tcp6"), pins media transfers to
	// that IP family.
	DialNetwork string
	// Playlist, when set, tells that URL is an HLS playlist of segments
	// that hold both tracks, not a file: Size is then 0.
	Playlist *Playlist
}

// Playlist is what the source says of the tracks an HLS playlist holds.
type Playlist struct {
	// Size is the bytes of both tracks together, which the saved file
	// comes close to.
	Size int64
	// Video and Audio are the tracks' lengths.
	Video, Audio time.Duration
}

// HasVideo reports whether the stream carries video.
func (s *Stream) HasVideo() bool { return s.VideoCodec != "" }

// HasAudio reports whether the stream carries audio.
func (s *Stream) HasAudio() bool { return s.AudioCodec != "" }

// ShortSide returns the smaller of width and height.
func (s *Stream) ShortSide() int { return min(s.Width, s.Height) }

// Class returns the quality class of the stream (ClassOf).
func (s *Stream) Class() int { return ClassOf(s.Width, s.Height) }

// classes are the quality classes people know.
var classes = []int{144, 240, 360, 480, 720, 1080, 1440, 2160, 4320}

// ClassOf returns the quality class of a picture: its short side, so
// 1080x1920 and 1920x1080 are both 1080p (PRD 6.2). A picture cropped to
// a wider shape counts as the 16:9 one it is as long as, as YouTube names
// it: 3840x1646 is 2160p, not "1646p". Only a class people know is taken
// so; a phone's odd long side keeps its short one.
func ClassOf(width, height int) int {
	short, long := min(width, height), max(width, height)
	for _, c := range classes {
		// Within 1 %, as encoders round a side to a multiple of 2 or 16.
		if c > short && abs(long*9-c*16) <= c*16/100 {
			return c
		}
	}
	return short
}

func abs(n int) int { return max(n, -n) }

// Vertical reports a portrait video.
func (s *Stream) Vertical() bool { return s.Height > s.Width }
