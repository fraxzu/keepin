// Package planner turns a media's streams and the user's preference into
// the options shown and the one chosen (PRD 6.2). It never touches the
// network, so every decision is testable offline.
package planner

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/platform"
)

// Kind is the tab an option belongs to.
type Kind string

const (
	Video Kind = "video"
	Audio Kind = "audio"
)

// Container is the output container.
type Container string

const (
	MP4  Container = "mp4"  // video with sound
	M4A  Container = "m4a"  // AAC audio
	WebM Container = "webm" // Opus audio, saved as the source gives it
	MP3  Container = "mp3"  // converted locally by FFmpeg (PRD 6.2)
)

// Ext returns the file extension of c, with its dot.
func (c Container) Ext() string { return "." + string(c) }

// Option is one choosable output.
type Option struct {
	ID        string
	Kind      Kind
	Container Container
	// Streams are the sources to download: one (a file holding all tracks)
	// or two (video and audio).
	Streams []platform.Stream
	Width   int
	Height  int
	// Class is the quality class (platform.ClassOf): 1080 for 1920x1080,
	// 1080x1920 and 1920x800.
	Class      int
	FPS        int
	VideoCodec string
	AudioCodec string
	// Size is the download size in bytes. SizeEstimated marks a size
	// computed from the bitrate (shown with ≈); 0 means unknown.
	Size          int64
	SizeEstimated bool
	// NoAudio marks a video whose source has no sound; it needs the user's
	// confirmation.
	NoAudio bool
	// Muxed tells that a single source file holds video and audio.
	Muxed bool
	// NoDecoder marks a video this device is known to lack the decoder for:
	// offered, but not chosen by itself while another fits.
	NoDecoder bool `json:",omitempty"`
	// Tool names the component the option needs ("ffmpeg" for MP3), ""
	// for none.
	Tool string
}

// Vertical reports a portrait video option.
func (o *Option) Vertical() bool { return o.Height > o.Width }

// Label returns a short description, such as "1920 × 1080 · MP4 · H.264".
func (o *Option) Label() string {
	if o.Kind == Audio {
		return fmt.Sprintf("%s · %s", strings.ToUpper(string(o.Container)), CodecName(o.AudioCodec))
	}
	s := fmt.Sprintf("%d × %d · %s · %s", o.Width, o.Height, strings.ToUpper(string(o.Container)), CodecName(o.VideoCodec))
	if o.FPS > 30 {
		s += fmt.Sprintf(" · %dfps", o.FPS)
	}
	if o.NoAudio {
		s += " · Tanpa audio"
	}
	return s
}

// ClassLabel names a quality class as people know it: "1080p", and the
// common name beside the two largest, "2160p (4K)" and "4320p (8K)"
// (PRD 6.2).
func ClassLabel(class int) string {
	switch class {
	case 2160:
		return "2160p (4K)"
	case 4320:
		return "4320p (8K)"
	}
	return fmt.Sprintf("%dp", class)
}

// IsH265 reports an H.265 (HEVC) video codec string.
func IsH265(codec string) bool {
	return strings.HasPrefix(codec, "hvc1") || strings.HasPrefix(codec, "hev1")
}

// IsAV1 reports an AV1 video codec string.
func IsAV1(codec string) bool { return strings.HasPrefix(codec, "av01") }

// PlaysEverywhere reports a video codec every device plays: H.264. The
// others offered, AV1 and H.265, need a decoder some lack.
func PlaysEverywhere(codec string) bool { return VideoRank(codec) == rankH264 }

// CodecName names a codec string for people.
func CodecName(codec string) string {
	switch {
	case strings.HasPrefix(codec, "avc1"), strings.HasPrefix(codec, "avc3"):
		return "H.264"
	case strings.HasPrefix(codec, "av01"):
		return "AV1"
	case IsH265(codec):
		return "H.265"
	case strings.HasPrefix(codec, "vp9"), strings.HasPrefix(codec, "vp09"):
		return "VP9"
	case codec == "mp4a.40.2":
		return "AAC"
	case codec == "mp4a.40.5":
		return "HE-AAC"
	case codec == "mp4a.40.29":
		return "HE-AACv2"
	case codec == "opus":
		return "Opus"
	}
	return codec
}

const (
	rankH265 = 1 + iota
	rankAV1
	rankH264
)

// VideoRank ranks how widely a video codec plays in MP4, 0 for codecs the
// MP4 output does not carry. H.264 plays everywhere; AV1 needs a recent
// decoder (Windows' AV1 extension, Android 10+ with a decoder), and H.265,
// TikTok's codec above 540p, one that Windows sells apart. So both are
// offered only for classes H.264 does not reach. VP9 is carried in WebM by
// YouTube and is not remuxed into MP4.
func VideoRank(codec string) int {
	switch {
	case strings.HasPrefix(codec, "avc1"), strings.HasPrefix(codec, "avc3"):
		return rankH264
	case strings.HasPrefix(codec, "av01"):
		return rankAV1
	case IsH265(codec):
		return rankH265
	}
	return 0
}

// isAAC tells AAC in MP4, which the MP4 and M4A outputs carry: AAC-LC,
// and HE-AAC v1 and v2 (Facebook's files), which every player of AAC
// plays and the native mux copies unchanged.
func isAAC(s *platform.Stream) bool {
	return s.Container == "mp4" && aacCodec(s.AudioCodec)
}

func aacCodec(c string) bool { return c == "mp4a.40.2" || c == "mp4a.40.5" || c == "mp4a.40.29" }

func isOpusWebM(s *platform.Stream) bool {
	return s.Container == "webm" && s.AudioCodec == "opus" && !s.HasVideo()
}

// Options lists the options of a media: one video option per quality
// class, highest first, then the audio options.
func Options(m *platform.Media) []Option {
	audio := bestAudio(m.Streams, isAAC)
	muxedAudio := smallestMuxed(m.Streams)
	var opts []Option
	byClass := map[int]Option{}
	consider := func(o Option) {
		cur, ok := byClass[o.Class]
		if !ok || better(&o, &cur) {
			byClass[o.Class] = o
		}
	}
	for _, s := range m.Streams {
		if !s.HasVideo() || s.Container != "mp4" || VideoRank(s.VideoCodec) == 0 || s.ShortSide() <= 0 {
			continue
		}
		o := Option{
			Kind: Video, Container: MP4,
			Width: s.Width, Height: s.Height, Class: s.Class(), FPS: s.FPS,
			VideoCodec: s.VideoCodec,
		}
		switch {
		case s.HasAudio():
			if !aacCodec(s.AudioCodec) {
				continue
			}
			o.Muxed = true
			o.AudioCodec = s.AudioCodec
			o.Streams = []platform.Stream{s}
		case audio != nil:
			o.AudioCodec = audio.AudioCodec
			o.Streams = []platform.Stream{s, *audio}
		case muxedAudio != nil:
			// No standalone AAC survived: borrow AAC audio from the best muxed
			// MP4 stream (e.g. itag 18) instead of dropping HD video classes.
			o.AudioCodec = muxedAudio.AudioCodec
			o.Streams = []platform.Stream{s, *muxedAudio}
		default:
			if hasAnyAudio(m.Streams) {
				// The video has sound, but not in a codec MP4 carries here.
				continue
			}
			o.NoAudio = true
			o.Streams = []platform.Stream{s}
		}
		o.Size, o.SizeEstimated = size(o.Streams, m.Duration)
		// By the short side, as in the queues saved before Class knew cropped
		// videos: a paused download must find its format again.
		o.ID = fmt.Sprintf("v%d-%s", s.ShortSide(), codecTag(o.VideoCodec))
		if o.Muxed {
			o.ID += "-muxed"
		}
		consider(o)
	}
	// H.264 already beats AV1 and H.265 within the same resolution class via
	// better(). Keep such a class that has no H.264 of its own, so a limit
	// like Up720 picks 720p AV1 instead of silently downgrading to 360p H.264.
	for _, o := range byClass {
		opts = append(opts, o)
	}
	slices.SortFunc(opts, func(a, b Option) int { return cmp.Compare(b.Class, a.Class) })
	// AAC audio: its own track, or else the sound of the smallest video
	// file that holds it, separated natively (PRD 6.2). The video's own
	// sound is kept; no other track replaces it.
	aac := audio
	if aac == nil {
		aac = muxedAudio
	}
	if aac != nil {
		o := Option{ID: "a-m4a", Kind: Audio, Container: M4A, AudioCodec: aac.AudioCodec, Streams: []platform.Stream{*aac}}
		o.Size, o.SizeEstimated = size(o.Streams, m.Duration)
		opts = append(opts, o)
	}
	opus := bestAudio(m.Streams, isOpusWebM)
	if opus != nil {
		o := Option{ID: "a-opus", Kind: Audio, Container: WebM, AudioCodec: "opus", Streams: []platform.Stream{*opus}}
		o.Size, o.SizeEstimated = size(o.Streams, m.Duration)
		opts = append(opts, o)
	}
	// MP3 is converted locally with FFmpeg from the best audio there is:
	// AAC, else Opus. FFmpeg only ever reads audio (PRD 7.1).
	if src := cmp.Or(aac, opus); src != nil {
		o := Option{ID: "a-mp3", Kind: Audio, Container: MP3, AudioCodec: "mp3", Streams: []platform.Stream{*src}, Tool: "ffmpeg"}
		o.Size, o.SizeEstimated = size(o.Streams, m.Duration)
		opts = append(opts, o)
	}
	return opts
}

// smallestMuxed returns the smallest single file holding video and AAC
// sound, to take its sound from.
func smallestMuxed(streams []platform.Stream) *platform.Stream {
	var best *platform.Stream
	for i := range streams {
		s := &streams[i]
		if !s.HasVideo() || s.Container != "mp4" || !aacCodec(s.AudioCodec) || VideoRank(s.VideoCodec) == 0 {
			continue
		}
		if best == nil || soundBefore(s, best) {
			best = s
		}
	}
	return best
}

// soundBefore reports that a is the better one to take the sound from: a
// file, then a playlist with the better sound (YouTube's small ones have
// less of it), then the smaller. An H.265 file only stands in: the sound
// comes from the same file as before Keepin read those.
func soundBefore(a, b *platform.Stream) bool {
	if ha, hb := IsH265(a.VideoCodec), IsH265(b.VideoCodec); ha != hb {
		return !ha
	}
	if pa, pb := a.Playlist != nil, b.Playlist != nil; pa != pb {
		return !pa
	} else if la, lb := a.AudioCodec == "mp4a.40.2", b.AudioCodec == "mp4a.40.2"; pa && la != lb {
		return la
	}
	return weight(a) < weight(b)
}

func weight(s *platform.Stream) int64 {
	if s.Size > 0 {
		return s.Size
	}
	if s.Bitrate > 0 {
		return s.Bitrate
	}
	return 1 << 62
}

func codecTag(codec string) string {
	switch VideoRank(codec) {
	case rankH264:
		return "h264"
	case rankAV1:
		return "av1"
	case rankH265:
		return "h265"
	}
	return "other"
}

// better decides between two video options of one class (PRD 6.2):
// compatibility, then the presence of sound, then a single source file at
// equal codec, then frame rate and bitrate.
func better(a, b *Option) bool {
	if ra, rb := VideoRank(a.VideoCodec), VideoRank(b.VideoCodec); ra != rb {
		return ra > rb
	}
	// A stream whose file was read beats one known only from the source's
	// word (owner, 2026-12-20: keep the valid alternative).
	if ua, ub := unverified(a), unverified(b); ua != ub {
		return !ua
	}
	if a.NoAudio != b.NoAudio {
		return !a.NoAudio
	}
	// A file goes on from any byte; a playlist stands in where there is none.
	if pa, pb := a.Streams[0].Playlist != nil, b.Streams[0].Playlist != nil; pa != pb {
		return !pa
	}
	if a.Muxed != b.Muxed {
		return a.Muxed
	}
	if a.FPS != b.FPS {
		return a.FPS > b.FPS
	}
	return a.Streams[0].Bitrate > b.Streams[0].Bitrate
}

// unverified reports an option with a stream whose probe failed.
func unverified(o *Option) bool {
	for _, s := range o.Streams {
		if s.Unverified {
			return true
		}
	}
	return false
}

func hasAnyAudio(streams []platform.Stream) bool {
	for _, s := range streams {
		if s.HasAudio() {
			return true
		}
	}
	return false
}

// bestAudio picks the best audio-only stream that ok accepts, preferring:
// 1. original over neutral over dubbed/descriptive and higher language pref
// 2. stereo/mono over multichannel surround (5.1 downmix attenuates dialogue)
// 3. usable bitrate (>= 96 kbps) before DRC tie-break (48k 139 never beats 128k)
// 4. the track as mixed over its DRC (Stable Volume) copy, DRC last
// 5. higher bitrate.
func bestAudio(streams []platform.Stream, ok func(*platform.Stream) bool) *platform.Stream {
	var best *platform.Stream
	for i := range streams {
		s := &streams[i]
		if s.HasVideo() || !s.HasAudio() || !ok(s) {
			continue
		}
		if best == nil || betterAudio(s, best) {
			best = s
		}
	}
	return best
}

const usableAudioBitrate = 96_000

func betterAudio(a, b *platform.Stream) bool {
	if a.AudioOriginal != b.AudioOriginal {
		return a.AudioOriginal
	}
	if a.AudioDubbed != b.AudioDubbed {
		return !a.AudioDubbed
	}
	if a.AudioLanguagePref != b.AudioLanguagePref {
		return a.AudioLanguagePref > b.AudioLanguagePref
	}
	if sa, sb := a.AudioChannels <= 2, b.AudioChannels <= 2; sa != sb {
		return sa
	}
	if ua, ub := a.Bitrate >= usableAudioBitrate, b.Bitrate >= usableAudioBitrate; ua != ub {
		return ua
	}
	// The track as mixed, not YouTube's dynamic-range-compressed (Stable
	// Volume) copy: DRC only when nothing else is left (owner, 2026-12-19).
	if a.IsDrc != b.IsDrc {
		return !a.IsDrc
	}
	return a.Bitrate > b.Bitrate
}

// size sums the known sizes of streams. When one is unknown it estimates
// from the bitrate and the duration (PRD 6.2); 0 when it cannot.
func size(streams []platform.Stream, d time.Duration) (int64, bool) {
	var total int64
	estimated := false
	for _, s := range streams {
		if s.Unverified {
			estimated = true // the source's word, not the file's
		}
		switch {
		case s.Size > 0:
			total += s.Size
		case s.Playlist != nil && s.Playlist.Size > 0:
			total += s.Playlist.Size
			estimated = true
		case s.Bitrate > 0 && d > 0:
			total += int64(float64(s.Bitrate) * d.Seconds() / 8)
			estimated = true
		default:
			return 0, false
		}
	}
	return total, estimated
}

// Preference is a queue quality preference (PRD 6.2).
type Preference string

const (
	// Auto takes the largest MP4 resolution each video offers; its stored
	// value stays "best" (PRD 6.2, v1.3).
	Auto     Preference = "best"
	Up1080   Preference = "1080"
	Up720    Preference = "720"
	Up480    Preference = "480"
	PrefM4A  Preference = "m4a"
	PrefOpus Preference = "opus"
	PrefMP3  Preference = "mp3"
)

// ParsePreference accepts the preference names, also "1080p" and "mp4".
func ParsePreference(s string) (Preference, error) {
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "p"))
	switch s {
	case "best", "auto", "otomatis", "highest", "tertinggi", "mp4":
		return Auto, nil
	case "1080", "720", "480":
		return Preference(s), nil
	case "m4a", "aac":
		return PrefM4A, nil
	case "opus", "webm":
		return PrefOpus, nil
	case "mp3":
		return PrefMP3, nil
	}
	return "", fmt.Errorf("unknown quality %q", s)
}

// Choose picks the option a preference asks for. For a resolution limit it
// takes the highest class at or below the limit; when only higher classes
// exist, it asks the user to choose (no_format) rather than exceed it. A
// video the device cannot play (NoDecoder) comes after those it can. An
// unavailable audio format is never silently replaced.
func Choose(opts []Option, p Preference) (Option, error) {
	switch p {
	case PrefM4A, PrefOpus, PrefMP3:
		want := map[Preference]Container{PrefM4A: M4A, PrefOpus: WebM, PrefMP3: MP3}[p]
		for _, o := range opts {
			if o.Kind == Audio && o.Container == want {
				return o, nil
			}
		}
		return Option{}, apperr.New(apperr.NoFormat, "%s audio is not available for this video", strings.ToUpper(string(p)))
	}
	limit := 1 << 30
	switch p {
	case Up1080:
		limit = 1080
	case Up720:
		limit = 720
	case Up480:
		limit = 480
	}
	var last *Option
	for i, o := range opts { // highest class first
		if o.Kind != Video || o.Class > limit {
			continue
		}
		if !o.NoDecoder {
			return o, nil
		}
		if last == nil {
			last = &opts[i]
		}
	}
	if last != nil {
		return *last, nil
	}
	return Option{}, apperr.New(apperr.NoFormat, "no video at or below %sp; choose a quality", p)
}

// Find returns the option with the given ID.
func Find(opts []Option, id string) (Option, bool) {
	for _, o := range opts {
		if o.ID == id {
			return o, true
		}
	}
	return Option{}, false
}

// FindAgain returns the option that stands for one chosen earlier, from a
// new reading of the same media: that option, or else the same quality and
// codec from the source's other kind of stream. YouTube serves one quality
// as separate files at one moment and as a playlist holding both tracks at
// the next, which is no other choice to the user.
func FindAgain(opts []Option, id string) (Option, bool) {
	if o, ok := Find(opts, id); ok {
		return o, true
	}
	for _, o := range opts {
		if strings.TrimSuffix(o.ID, "-muxed") == strings.TrimSuffix(id, "-muxed") {
			return o, true
		}
	}
	return Option{}, false
}
