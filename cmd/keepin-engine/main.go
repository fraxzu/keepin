// Command keepin-engine is Keepin Desktop's Phase 1 test executable: the
// native YouTube engine without the UI (which comes in Phase 2). It looks
// up a link, lists the qualities, downloads, joins and verifies a file,
// checks MP4 files against Keepin's contract, and idles for benchmarks.
//
// It runs no external program: no yt-dlp, FFmpeg or Deno.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/hostfs"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/media/mp4mux"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform/youtube"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "0.1.0-phase1-dev"

const usage = `keepin-engine %s — Keepin Desktop Phase 1 engine test tool

Usage:
  keepin-engine info <link> [--json] [--thumb FILE]
  keepin-engine diagnose <youtube-link>
  keepin-engine download <link> [--quality Q | --option ID] [--out DIR]
                         [--allow-no-audio] [--cancel-after DUR] [--json]
  keepin-engine check <file.mp4> [--video] [--audio] [--duration SEC]
  keepin-engine mux -o OUT [--audio-only] INPUT...
  keepin-engine idle [--seconds N]
  keepin-engine version

Quality Q: best, 1080, 720, 480, m4a, opus (default 1080).
Default folder: Downloads\Keepin. Ctrl+C cancels a download cleanly.
Common: --lang id|en for messages.
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, usage, version)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cmd, rest := args[0], args[1:]
	var err error
	switch cmd {
	case "info":
		err = cmdInfo(ctx, rest)
	case "diagnose":
		if len(rest) != 1 {
			return report(usageError("diagnose takes one YouTube link"))
		}
		// Keep the detailed error (which may include a URL) out of reports.
		ctx, d := youtube.WithDiagnostics(ctx)
		_, err := engine.New(hostfs.Local{}).Lookup(ctx, rest[0])
		if detail := d.String(); detail != "" {
			fmt.Println(detail)
		}
		if err != nil {
			fmt.Println("Hasil ·", apperr.CodeOf(err))
			if apperr.RefusalOf(err) == apperr.VerifyHuman {
				fmt.Println("YouTube meminta verifikasi manusia.")
			}
			return 1
		}
		fmt.Println("Hasil · format tersedia")
		return 0
	case "download":
		err = cmdDownload(ctx, rest)
	case "check":
		err = cmdCheck(rest)
	case "mux":
		err = cmdMux(ctx, rest)
	case "idle":
		err = cmdIdle(ctx, rest)
	case "version", "--version", "-v":
		fmt.Printf("keepin-engine %s (%s, %s/%s)\n", version, runtime.Version(), runtime.GOOS, runtime.GOARCH)
	case "help", "--help", "-h":
		fmt.Printf(usage, version)
	default:
		fmt.Fprintf(os.Stderr, usage, version)
		return 2
	}
	return report(err)
}

var lang = "id"

// report prints an error with its stable code and returns the exit code.
func report(err error) int {
	if err == nil {
		return 0
	}
	var usageErr usageError
	if errors.As(err, &usageErr) {
		fmt.Fprintln(os.Stderr, "keepin-engine:", err)
		return 2
	}
	code := apperr.CodeOf(err)
	fmt.Fprintf(os.Stderr, "\nGagal [%s] %s\n", code, apperr.Message(code, lang))
	fmt.Fprintf(os.Stderr, "  detail: %v\n", err)
	var ae *apperr.Error
	if errors.As(err, &ae) {
		if ae.RetryAfter > 0 {
			fmt.Fprintf(os.Stderr, "  coba lagi setelah %d detik\n", ae.RetryAfter)
		}
		if ae.Fallback {
			fmt.Fprintln(os.Stderr, "  jalur cadangan yt-dlp (Phase 3) dapat mencoba video ini")
		}
	}
	if code == apperr.Canceled {
		return 130
	}
	return 1
}

type usageError string

func (u usageError) Error() string { return string(u) }

// parse parses flags that may come before or after the positional
// arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	fs.StringVar(&lang, "lang", lang, "")
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, usageError(err.Error())
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func cmdInfo(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	thumb := fs.String("thumb", "", "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageError("info takes one link")
	}
	e := engine.New(hostfs.Local{})
	start := time.Now()
	lk, err := e.Lookup(ctx, pos[0])
	if err != nil {
		return err
	}
	elapsed := time.Since(start)
	if *asJSON {
		return printJSON(lookupJSON(lk, elapsed))
	}
	m := lk.Media
	fmt.Printf("Platform   %s%s\n", lk.Link.Platform.Name(), map[bool]string{true: " · Shorts", false: ""}[lk.Link.Short])
	fmt.Printf("Judul      %s\n", m.Title)
	fmt.Printf("Kanal      %s\n", m.Author)
	fmt.Printf("Durasi     %s\n", clock(m.Duration))
	if t, ok := m.BestThumbnail(); ok {
		fmt.Printf("Gambar     %s (%d × %d)\n", t.URL, t.Width, t.Height)
	}
	fmt.Printf("Dibaca     %d ms (jalur Go · klien visionos)\n\n", elapsed.Milliseconds())
	printOptions(lk.Options)
	if *thumb != "" {
		b, err := e.Thumbnail(ctx, m)
		if err != nil {
			return err
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil {
			return apperr.Wrap(apperr.Unavailable, err, "thumbnail does not decode")
		}
		if err := os.WriteFile(*thumb, b, 0o644); err != nil {
			return err
		}
		fmt.Printf("\nGambar pratinjau disimpan: %s (%s %d × %d, %d byte)\n", *thumb, format, cfg.Width, cfg.Height, len(b))
	}
	return nil
}

func printOptions(opts []planner.Option) {
	fmt.Println("Video")
	for _, o := range opts {
		if o.Kind != planner.Video {
			continue
		}
		mark := "MP4 · " + planner.ClassLabel(o.Class)
		orient := "horizontal"
		if o.Vertical() {
			orient = "vertikal"
		}
		fmt.Printf("  %-14s %-34s %-10s %-17s %s\n", o.ID, o.Label(), orient, mark, sizeText(o))
	}
	fmt.Println("Audio")
	for _, o := range opts {
		if o.Kind == planner.Audio {
			fmt.Printf("  %-14s %-34s %-10s %-17s %s\n", o.ID, o.Label(), "", "", sizeText(o))
		}
	}
}

func sizeText(o planner.Option) string {
	switch {
	case o.Size == 0:
		return "Ukuran belum diketahui"
	case o.SizeEstimated:
		return "≈" + mb(o.Size)
	}
	return mb(o.Size)
}

func mb(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/1e6) }

func clock(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

func cmdDownload(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	quality := fs.String("quality", "1080", "")
	optionID := fs.String("option", "", "")
	out := fs.String("out", "", "")
	allowNoAudio := fs.Bool("allow-no-audio", false, "")
	cancelAfter := fs.Duration("cancel-after", 0, "")
	asJSON := fs.Bool("json", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageError("download takes one link")
	}
	dir := *out
	if dir == "" {
		dl, err := hostfs.DownloadsDir()
		if err != nil {
			return apperr.Wrap(apperr.FolderDenied, err, "finding the Downloads folder")
		}
		dir = filepath.Join(dl, "Keepin")
	}
	if *cancelAfter > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *cancelAfter)
		defer cancel()
		ctx = cancelAsUser(ctx)
	}
	e := engine.New(hostfs.Local{})
	start := time.Now()
	lk, err := e.Lookup(ctx, pos[0])
	if err != nil {
		return err
	}
	var opt planner.Option
	if *optionID != "" {
		o, ok := planner.Find(lk.Options, *optionID)
		if !ok {
			return apperr.New(apperr.NoFormat, "option %q is not offered", *optionID)
		}
		opt = o
	} else {
		p, err := planner.ParsePreference(*quality)
		if err != nil {
			return usageError(err.Error())
		}
		if opt, err = planner.Choose(lk.Options, p); err != nil {
			return err
		}
	}
	if !*asJSON {
		fmt.Printf("%s · %s\n", lk.Media.Title, clock(lk.Media.Duration))
		fmt.Printf("Pilihan  %s (%s) · %s\n", opt.ID, opt.Label(), sizeText(opt))
		fmt.Printf("Simpan ke %s\n", dir)
	}
	pr := newProgressPrinter(!*asJSON)
	res, err := e.Run(ctx, engine.Job{Media: lk.Media, Option: opt, Dir: dir, AllowNoAudio: *allowNoAudio}, pr.show)
	pr.done()
	if err != nil {
		return err
	}
	elapsed := time.Since(start)
	if *asJSON {
		return printJSON(resultJSON(lk, opt, res, elapsed))
	}
	fmt.Printf("\nSelesai  %s\n", res.Path)
	fmt.Printf("Ukuran   %s (%d byte) · diunduh %s · %s · URL diperbarui %d kali\n", mb(res.Size), res.Size, mb(res.Downloaded), elapsed.Round(10*time.Millisecond), res.Refreshes)
	printVerification(res)
	return nil
}

// cancelAsUser turns a deadline into a plain cancellation, as Ctrl+C.
func cancelAsUser(ctx context.Context) context.Context {
	c, cancel := context.WithCancel(context.WithoutCancel(ctx))
	go func() { <-ctx.Done(); cancel() }()
	return c
}

func printVerification(res *engine.Result) {
	if r := res.MP4; r != nil {
		fmt.Printf("Periksa  MP4 progresif · faststart · %s · durasi %.3f s\n", strings.Join(r.Boxes, " → "), r.Duration.Seconds())
		for _, t := range r.Tracks {
			dims := ""
			if t.Width > 0 {
				dims = fmt.Sprintf(" %d×%d", t.Width, t.Height)
			}
			fmt.Printf("         %s %s%s · %d sampel · %.3f s · mulai %+.3f s · %d keyframe\n",
				t.Handler, t.Codec, dims, t.Samples, t.Duration.Seconds(), t.Start.Seconds(), t.SyncCount)
		}
	}
	if r := res.WebM; r != nil {
		fmt.Printf("Periksa  WebM · %v · durasi %.3f s · %d cluster\n", r.Codecs, r.Duration.Seconds(), r.Clusters)
	}
}

// progressPrinter draws one updating progress line.
type progressPrinter struct {
	on        bool
	stage     engine.Stage
	lastAt    time.Time
	lastBytes int64
	speed     float64
	start     time.Time
	width     int
}

func newProgressPrinter(on bool) *progressPrinter {
	return &progressPrinter{on: on, start: time.Now()}
}

var stageNames = map[engine.Stage]string{
	engine.StageDownloading: "Mengunduh",
	engine.StageMuxing:      "Menggabungkan",
	engine.StageVerifying:   "Memeriksa hasil",
	engine.StageFinalizing:  "Menyimpan",
}

func (p *progressPrinter) show(pr engine.Progress) {
	if !p.on {
		return
	}
	now := time.Now()
	if pr.Stage != p.stage {
		if p.stage != "" {
			fmt.Println()
		}
		p.stage, p.lastAt, p.lastBytes, p.speed = pr.Stage, now, pr.Done, 0
	}
	if dt := now.Sub(p.lastAt).Seconds(); dt > 0.2 {
		inst := float64(pr.Done-p.lastBytes) / dt
		if p.speed == 0 {
			p.speed = inst
		} else {
			p.speed = 0.7*p.speed + 0.3*inst
		}
		p.lastAt, p.lastBytes = now, pr.Done
	}
	line := stageNames[pr.Stage]
	switch {
	case pr.Total > 0:
		line += fmt.Sprintf("  %5.1f%%  %s / %s", 100*float64(pr.Done)/float64(pr.Total), mb(pr.Done), mb(pr.Total))
		if pr.Stage == engine.StageDownloading && p.speed > 0 {
			eta := time.Duration(float64(pr.Total-pr.Done) / p.speed * float64(time.Second))
			line += fmt.Sprintf("  %.1f MB/dtk  sisa %s", p.speed/1e6, clock(eta))
		}
	case pr.Done > 0:
		line += "  " + mb(pr.Done) + " diterima"
	}
	pad := max(0, p.width-len(line))
	p.width = len(line)
	fmt.Print("\r" + line + strings.Repeat(" ", pad))
}

func (p *progressPrinter) done() {
	if p.on && p.stage != "" {
		fmt.Println()
	}
}

func cmdCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	video := fs.Bool("video", false, "")
	audio := fs.Bool("audio", false, "")
	seconds := fs.Float64("duration", 0, "")
	asJSON := fs.Bool("json", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageError("check takes one file")
	}
	want := mp4check.Expect{Video: *video, Audio: *audio}
	d := time.Duration(*seconds * float64(time.Second))
	if *video {
		want.VideoDuration = d
	} else {
		want.AudioDuration = d
	}
	rep, err := mp4check.File(pos[0], want)
	if *asJSON && rep != nil {
		printJSON(rep)
	}
	if err != nil {
		return apperr.Wrap(apperr.MediaInvalid, err, "%s", filepath.Base(pos[0]))
	}
	if !*asJSON {
		printVerification(&engine.Result{MP4: rep})
		fmt.Println("Lulus kontrak MP4 Keepin (PRD 6.3).")
	}
	return nil
}

func cmdMux(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("mux", flag.ContinueOnError)
	out := fs.String("o", "", "")
	audioOnly := fs.Bool("audio-only", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if *out == "" || len(pos) == 0 {
		return usageError("mux needs -o OUT and inputs")
	}
	start := time.Now()
	res, err := mp4mux.Mux(ctx, pos, *out, mp4mux.Options{Video: !*audioOnly, Audio: true, AudioOnly: *audioOnly})
	if err != nil {
		return apperr.Wrap(apperr.MediaInvalid, err, "mux")
	}
	fmt.Printf("Ditulis %s (%d byte, %.3f s) dalam %v\n", *out, res.Size, res.Duration.Seconds(), time.Since(start).Round(time.Millisecond))
	rep, err := mp4check.File(*out, mp4check.Expect{Video: !*audioOnly, Audio: true})
	if err != nil {
		return apperr.Wrap(apperr.MediaInvalid, err, "check")
	}
	printVerification(&engine.Result{MP4: rep})
	return nil
}

// cmdIdle readies the engine and waits, so its resident memory, CPU and
// readiness can be measured from outside (PRD 12.2 item 7).
func cmdIdle(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("idle", flag.ContinueOnError)
	seconds := fs.Int("seconds", 0, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	e := engine.New(hostfs.Local{})
	_ = e
	ready := sinceProcessStart()
	fmt.Printf("READY %.1f ms since process creation (pid %d)\n", float64(ready.Microseconds())/1000, os.Getpid())
	if *seconds > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(*seconds) * time.Second):
		}
		return nil
	}
	<-ctx.Done()
	return nil
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

type optionJSON struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Container     string   `json:"container"`
	Width         int      `json:"width,omitempty"`
	Height        int      `json:"height,omitempty"`
	Class         int      `json:"class,omitempty"`
	FPS           int      `json:"fps,omitempty"`
	VideoCodec    string   `json:"videoCodec,omitempty"`
	AudioCodec    string   `json:"audioCodec,omitempty"`
	Size          int64    `json:"size"`
	SizeEstimated bool     `json:"sizeEstimated,omitempty"`
	NoAudio       bool     `json:"noAudio,omitempty"`
	Streams       []string `json:"streams"`
}

func lookupJSON(lk *engine.Lookup, elapsed time.Duration) map[string]any {
	var opts []optionJSON
	for _, o := range lk.Options {
		oj := optionJSON{ID: o.ID, Kind: string(o.Kind), Container: string(o.Container), Width: o.Width, Height: o.Height,
			Class: o.Class, FPS: o.FPS, VideoCodec: o.VideoCodec, AudioCodec: o.AudioCodec, Size: o.Size,
			SizeEstimated: o.SizeEstimated, NoAudio: o.NoAudio}
		for _, s := range o.Streams {
			oj.Streams = append(oj.Streams, s.ID)
		}
		opts = append(opts, oj)
	}
	thumb, _ := lk.Media.BestThumbnail()
	// Signed stream URLs are never printed.
	return map[string]any{
		"platform": lk.Link.Platform, "id": lk.Media.ID, "short": lk.Link.Short, "pageUrl": lk.Media.PageURL,
		"title": lk.Media.Title, "author": lk.Media.Author, "durationMs": lk.Media.Duration.Milliseconds(),
		"thumbnail": thumb, "options": opts, "lookupMs": elapsed.Milliseconds(),
	}
}

func resultJSON(lk *engine.Lookup, opt planner.Option, res *engine.Result, elapsed time.Duration) map[string]any {
	return map[string]any{
		"id": lk.Media.ID, "option": opt.ID, "path": res.Path, "size": res.Size, "downloaded": res.Downloaded,
		"durationMs": res.Duration.Milliseconds(), "elapsedMs": elapsed.Milliseconds(), "refreshes": res.Refreshes, "mp4": res.MP4, "webm": res.WebM,
	}
}
