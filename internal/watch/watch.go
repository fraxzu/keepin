// Package watch lets the system's player stream a video whose picture and
// sound YouTube lists as two playlists. Windows' own player stalls on such a
// pair, so Keepin serves it, on this device only and only while it plays,
// one playlist whose segments hold both. Nothing is written to disk.
package watch

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// maxClass is the shorter side streamed at most: enough for a look.
const maxClass = 720

const maxBody = 32 << 20

// ErrUnsupported is a source this package cannot join.
var ErrUnsupported = errors.New("watch: the source is of another kind")

type part struct {
	url    string
	length float64
}

// Relay serves one video.
type Relay struct {
	hc           *http.Client
	video, audio []part
	host, prefix string
	ctx          context.Context
	stop         context.CancelFunc
}

// Open reads the playlist at master and serves its H.264 picture joined with
// its AAC sound.
func Open(ctx context.Context, hc *http.Client, master string) (*Relay, error) {
	at, err := url.Parse(master)
	if err != nil {
		return nil, ErrUnsupported
	}
	r := &Relay{hc: hc}
	body, err := r.get(ctx, master)
	if err != nil {
		return nil, err
	}
	video, audio, err := choose(body, at)
	if err != nil {
		return nil, err
	}
	var errs [2]error
	var wg sync.WaitGroup
	for i, l := range []struct {
		from string
		to   *[]part
	}{{video, &r.video}, {audio, &r.audio}} {
		wg.Go(func() {
			b, err := r.get(ctx, l.from)
			if err == nil {
				*l.to, err = parts(b, l.from)
			}
			errs[i] = err
		})
	}
	wg.Wait()
	if err := errors.Join(errs[0], errs[1]); err != nil {
		return nil, err
	}
	// Both are cut at the same times, or they could not be joined in pairs.
	if len(r.video) != len(r.audio) {
		return nil, ErrUnsupported
	}
	for i := range r.video {
		if math.Abs(r.video[i].length-r.audio[i].length) > 0.25 {
			return nil, ErrUnsupported
		}
	}
	return r, r.serve()
}

// serve listens on this device alone, at an address no other program knows.
// Of an HTTP server it needs so little that net/http's own, with HTTP/2 in
// it, would be most of what this feature adds to Keepin.
func (r *Relay) serve() error {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	var secret [16]byte
	rand.Read(secret[:])
	r.host, r.prefix = ln.Addr().String(), "/"+hex.EncodeToString(secret[:])+"/"
	r.ctx, r.stop = context.WithCancel(context.Background())
	context.AfterFunc(r.ctx, func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				r.stop()
				return
			}
			go r.talk(conn)
		}
	}()
	return nil
}

// talk answers the requests of one connection, one after another.
func (r *Relay) talk(conn net.Conn) {
	defer conn.Close()
	defer context.AfterFunc(r.ctx, func() { conn.Close() })()
	// A player asks for some hundred bytes a segment.
	in := bufio.NewReader(io.LimitReader(conn, 4<<20))
	for {
		q, err := http.ReadRequest(in)
		if err != nil || q.ContentLength != 0 {
			return
		}
		status, kind, body := r.answer(q)
		res := http.Response{StatusCode: status, ProtoMajor: 1, ProtoMinor: 1, Request: q, Header: http.Header{}, Close: q.Close,
			ContentLength: int64(len(body)), Body: io.NopCloser(bytes.NewReader(body))}
		if kind != "" {
			res.Header.Set("Content-Type", kind)
		}
		if res.Write(conn) != nil || q.Close {
			return
		}
	}
}

// URL is what the player opens.
func (r *Relay) URL() string { return "http://" + r.host + r.prefix + "video.m3u8" }

// Close stops serving.
func (r *Relay) Close() { r.stop() }

func (r *Relay) answer(q *http.Request) (status int, kind string, body []byte) {
	name, ok := strings.CutPrefix(q.URL.Path, r.prefix)
	if !ok || q.Host != r.host || q.Method != http.MethodGet && q.Method != http.MethodHead {
		return http.StatusNotFound, "", nil
	}
	if name == "video.m3u8" {
		longest := 1.0
		var list strings.Builder
		for i, p := range r.video {
			longest = max(longest, p.length)
			fmt.Fprintf(&list, "#EXTINF:%.6f,\n%d.ts\n", p.length, i)
		}
		return http.StatusOK, "application/vnd.apple.mpegurl", fmt.Appendf(nil,
			"#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-TARGETDURATION:%d\n%s#EXT-X-ENDLIST\n", int(math.Ceil(longest)), list.String())
	}
	number, isPart := strings.CutSuffix(name, ".ts")
	i, err := strconv.Atoi(number)
	if !isPart || err != nil || i < 0 || i >= len(r.video) {
		return http.StatusNotFound, "", nil
	}
	var video, audio []byte
	var verr, aerr error
	var wg sync.WaitGroup
	wg.Go(func() { video, verr = r.get(r.ctx, r.video[i].url) })
	wg.Go(func() { audio, aerr = r.get(r.ctx, r.audio[i].url) })
	wg.Wait()
	if errors.Join(verr, aerr) != nil {
		return http.StatusBadGateway, "", nil
	}
	both, err := join(video, audio)
	if err != nil {
		return http.StatusBadGateway, "", nil
	}
	return http.StatusOK, "video/mp2t", both
}

func (r *Relay) get(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrUnsupported
	}
	res, err := r.hc.Do(req)
	if err != nil {
		return nil, errors.New("watch: the source did not answer") // without its address
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("watch: the source answered %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, errors.New("watch: the answer ended early")
	}
	if len(b) > maxBody {
		return nil, ErrUnsupported
	}
	return b, nil
}

var attribute = regexp.MustCompile(`([A-Z0-9-]+)=("[^"]*"|[^,]*)`)

func attributes(line string) map[string]string {
	out := map[string]string{}
	_, list, _ := strings.Cut(line, ":")
	for _, m := range attribute.FindAllStringSubmatch(list, -1) {
		out[m[1]] = strings.Trim(m[2], `"`)
	}
	return out
}

// choose picks the largest H.264 picture up to maxClass with AAC-LC sound,
// which every system decodes.
func choose(master []byte, at *url.URL) (video, audio string, err error) {
	sounds := map[string]string{}
	best := -1
	var group string
	var next map[string]string
	in := bufio.NewScanner(bytes.NewReader(master))
	in.Buffer(nil, 1<<20)
	type found struct{ group, address string }
	var pick found
	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		switch {
		case strings.HasPrefix(line, "#EXT-X-MEDIA:"):
			// The track played by itself, among those in several languages.
			if a := attributes(line); a["TYPE"] == "AUDIO" && (sounds[a["GROUP-ID"]] == "" || a["DEFAULT"] == "YES") {
				sounds[a["GROUP-ID"]] = a["URI"]
			}
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			next = attributes(line)
		case line != "" && !strings.HasPrefix(line, "#") && next != nil:
			var w, h int
			fmt.Sscanf(next["RESOLUTION"], "%dx%d", &w, &h)
			side := min(w, h)
			if strings.Contains(next["CODECS"], "avc1") && strings.Contains(next["CODECS"], "mp4a.40.2") && side <= maxClass && side > best {
				best, pick = side, found{next["AUDIO"], line}
			}
			next = nil
		}
	}
	group = pick.group
	if best < 0 || sounds[group] == "" {
		return "", "", ErrUnsupported
	}
	v, err1 := at.Parse(pick.address)
	a, err2 := at.Parse(sounds[group])
	if errors.Join(err1, err2) != nil || v.Scheme != at.Scheme || a.Scheme != at.Scheme {
		return "", "", ErrUnsupported
	}
	return v.String(), a.String(), nil
}

func parts(playlist []byte, from string) ([]part, error) {
	base, err := url.Parse(from)
	if err != nil {
		return nil, ErrUnsupported
	}
	var out []part
	length := 0.0
	ended := false
	in := bufio.NewScanner(bytes.NewReader(playlist))
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		line := strings.TrimSpace(in.Text())
		switch {
		case strings.HasPrefix(line, "#EXTINF:"):
			number, _, _ := strings.Cut(strings.TrimPrefix(line, "#EXTINF:"), ",")
			length, _ = strconv.ParseFloat(number, 64)
		case line == "#EXT-X-ENDLIST":
			ended = true
		case strings.HasPrefix(line, "#EXT-X-MAP"), strings.HasPrefix(line, "#EXT-X-KEY"), strings.HasPrefix(line, "#EXT-X-BYTERANGE"):
			return nil, ErrUnsupported
		case line != "" && !strings.HasPrefix(line, "#"):
			u, err := base.Parse(line)
			if err != nil || u.Scheme != base.Scheme || length <= 0 {
				return nil, ErrUnsupported
			}
			out = append(out, part{u.String(), length})
			length = 0
		}
	}
	if !ended || len(out) == 0 {
		return nil, ErrUnsupported // a live stream has no end
	}
	return out, nil
}
