package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/media/mp4check"
	"keepin.my.id/desktop/internal/planner"
)

// A host with its own converter needs no FFmpeg for MP3 (Android).
func TestMP3ThroughTheHost(t *testing.T) {
	files, js, _ := tiktokFixture(t)
	cdn, _ := cdnServer(t, files)
	ft := &fakeTools{ytdlp: map[string]string{tiktokPage: js(cdn.URL)}}
	e := ytdlpEngine(t, ft, cdn, tools{components.YtDlp: true})
	lk, err := e.Lookup(context.Background(), tiktokPage)
	if err != nil {
		t.Fatal(err)
	}
	opt, _ := planner.Find(lk.Options, "a-mp3")
	run := func(ctx context.Context, convert ConvertMP3) (*Result, []Progress, string, error) {
		e.MP3 = convert
		dir := t.TempDir()
		var seen []Progress
		res, err := e.Run(ctx, Job{Media: lk.Media, Option: opt, Dir: dir}, func(p Progress) { seen = append(seen, p) })
		return res, seen, dir, err
	}
	res, seen, _, err := run(context.Background(), func(_ context.Context, in, out string, progress func(int64)) error {
		rep, err := mp4check.File(in, mp4check.Expect{Audio: true})
		if err != nil || rep.Video() != nil {
			t.Errorf("the converter is given %+v, %v", rep, err)
		}
		length := rep.Audio().Duration
		progress(length.Microseconds() * 2) // never beyond the whole
		return os.WriteFile(out, mp3Frames(length), 0o600)
	})
	if err != nil || filepath.Ext(res.Path) != ".mp3" || res.MP3 == nil {
		t.Fatalf("result %+v, %v", res, err)
	}
	if ft.ffRuns != 0 {
		t.Error("FFmpeg ran")
	}
	if i := slices.IndexFunc(seen, func(p Progress) bool { return p.Stage == StageConverting }); i < 0 {
		t.Error("the conversion is not a stage of its own")
	}
	for _, p := range seen {
		if p.Total > 0 && p.Done > p.Total {
			t.Errorf("progress %+v", p)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	for _, v := range []struct {
		name string
		ctx  context.Context
		do   ConvertMP3
		want apperr.Code
	}{
		{"fails", context.Background(), func(context.Context, string, string, func(int64)) error { return errors.New("no decoder") }, apperr.MediaInvalid},
		{"full disk", context.Background(), func(context.Context, string, string, func(int64)) error { return &os.PathError{Err: syscall.ENOSPC} }, apperr.DiskFull},
		{"cut short", context.Background(), func(_ context.Context, _, out string, _ func(int64)) error {
			return os.WriteFile(out, mp3Frames(1e9), 0o600)
		}, apperr.MediaInvalid},
		{"canceled", ctx, func(ctx context.Context, _, _ string, _ func(int64)) error { cancel(); return ctx.Err() }, apperr.Canceled},
	} {
		_, _, dir, err := run(v.ctx, v.do)
		if v.want == apperr.Canceled && errors.Is(err, context.Canceled) {
			err = nil
		} else if apperr.CodeOf(err) != v.want {
			t.Errorf("%s: %v", v.name, err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s leaves %v", v.name, left)
		}
	}
}
