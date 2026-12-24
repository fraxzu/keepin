package pictures

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// drawer is a system that draws every file but those it is told about.
type drawer struct {
	asked []string
	on    map[string]func(ctx context.Context) error
}

func (d *drawer) draw(ctx context.Context, path string, side int) (image.Image, error) {
	d.asked = append(d.asked, path)
	if fn := d.on[path]; fn != nil {
		if err := fn(ctx); err != nil {
			return nil, err
		}
	}
	return image.NewRGBA(image.Rect(0, 0, side*9/16, side)), nil
}

func always(string) bool { return true }

func TestFillDrawsWhatIsMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := open(t)
		if err := s.Put("a1", pngOf(t, 8, 8)); err != nil {
			t.Fatal(err)
		}
		had := s.Get("a1")
		var told []string
		s.OnChange(func(k string) { told = append(told, k) })
		fail := func(context.Context) error { return errors.New("no such file") }
		d := &drawer{on: map[string]func(context.Context) error{"gone.mp4": fail}}
		start := time.Now()
		s.Fill(t.Context(), []Saved{{"a1", "has one.mp4"}, {"b2", "gone.mp4"}, {"c3", "song.m4a"}, {"d4", "song.MP3"},
			{"e5", "old.MP4"}, {"f6", "old.webm"}, {"a7", ""}}, always, d.draw)
		if want := []string{"gone.mp4", "old.MP4", "old.webm"}; !slices.Equal(d.asked, want) {
			t.Fatalf("asked for %q, want %q, each once", d.asked, want)
		}
		if !slices.Equal(told, []string{"e5", "f6"}) {
			t.Fatalf("told %q", told)
		}
		if string(s.Get("a1")) != string(had) || s.Has("b2") || s.Has("c3") || s.Has("d4") || !s.Has("a1") || !s.Has("e5") {
			t.Fatal("kept the wrong pictures")
		}
		img, err := Decode(s.Get("e5"))
		if err != nil || img.Bounds().Dx() != Side*9/16 || img.Bounds().Dy() != Side {
			t.Fatalf("a portrait video's picture: %v, %v", img.Bounds(), err)
		}
		if took := time.Since(start); took != 3*drawRest {
			t.Errorf("rested %v", took)
		}
	})
}

// An entry that goes while its picture is drawn, or written, leaves none.
func TestFillLeavesNoOrphan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := open(t)
		kept := map[string]bool{"b2": true, "c3": true}
		s.OnChange(func(k string) { delete(kept, k) }) // written: c3 goes only now
		d := &drawer{on: map[string]func(context.Context) error{"b.mp4": func(context.Context) error { delete(kept, "b2"); return nil }}}
		s.Fill(t.Context(), []Saved{{"a1", "a.mp4"}, {"b2", "b.mp4"}, {"c3", "c.mp4"}}, func(k string) bool { return kept[k] }, d.draw)
		if !slices.Equal(d.asked, []string{"b.mp4", "c.mp4"}) {
			t.Fatalf("asked for %q", d.asked)
		}
		if s.Has("a1") || s.Has("b2") || s.Has("c3") || len(s.ledger.Paths()) != 0 {
			t.Fatal("a removed entry has a picture")
		}
	})
}

// A drive that does not answer is asked once, and the others go on.
func TestFillPassesOverADriveThatHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := open(t)
		hang := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
		near, far, more := `C:\a.mp4`, `Z:\b.mp4`, `Z:\c.mp4`
		if filepath.VolumeName(near) == "" {
			t.Skip("no drives on this system")
		}
		d := &drawer{on: map[string]func(context.Context) error{far: hang}}
		start := time.Now()
		s.Fill(t.Context(), []Saved{{"b2", far}, {"c3", more}, {"a1", near}}, always, d.draw)
		if !slices.Equal(d.asked, []string{far, near}) || !s.Has("a1") || s.Has("b2") || s.Has("c3") {
			t.Fatalf("asked for %q", d.asked)
		}
		if took := time.Since(start); took != drawWait+2*drawRest {
			t.Errorf("took %v", took)
		}
	})
}

func TestFillStopsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := open(t)
		ctx, cancel := context.WithCancel(t.Context())
		d := &drawer{on: map[string]func(context.Context) error{"b.mp4": func(ctx context.Context) error {
			cancel()
			return nil // drawn all the same, and too late
		}}}
		start := time.Now()
		s.Fill(ctx, []Saved{{"a1", "a.mp4"}, {"b2", "b.mp4"}, {"c3", "c.mp4"}}, always, d.draw)
		if !slices.Equal(d.asked, []string{"a.mp4", "b.mp4"}) || !s.Has("a1") || s.Has("b2") {
			t.Fatalf("asked for %q after the stop", d.asked)
		}
		if took := time.Since(start); took != drawRest {
			t.Errorf("took %v to stop", took)
		}
	})
}
