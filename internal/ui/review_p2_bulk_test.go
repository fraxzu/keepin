// Codex review of Phase 2 (PRD U23 through the UI): a bulk paste with the
// real job manager shows each item's own resolution in both languages.
package ui

import (
	"context"
	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/settings"
	"testing"
	"time"
)

type auditLooker struct{ *fakeLooker }

func (a auditLooker) Run(ctx context.Context, j engine.Job, cb func(engine.Progress)) (*engine.Result, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func TestCodexU23ThroughUI(t *testing.T) {
	for _, l := range []string{"en", "id"} {
		for _, p := range []planner.Preference{planner.Auto, planner.Up1080} {
			t.Run(l+"-"+string(p), func(t *testing.T) {
				if err := RegisterFonts(); err != nil {
					t.Fatal(err)
				}
				f := auditLooker{&fakeLooker{videos: u22Videos()}}
				mgr := jobs.New(f, 2)
				st := settings.Defaults()
				st.Language = l
				st.Quality = string(p)
				d := Deps{Looker: f, Jobs: mgr, Initial: st, DefaultDir: t.TempDir(), Settings: &settings.Store{}}
				var app *App
				tt := ui.NewTesterWith(View(d, func(a *App) { app = a }, func() {}), 960, 680, ui.TesterOptions{})
				defer tt.Close()
				defer mgr.Shutdown(context.Background())
				tt.Frame()
				label := "Tempel tautan"
				if l == "en" {
					label = "Paste a link"
				}
				if err := tt.Focus(label); err != nil {
					t.Fatal(err)
				}
				tt.SetClipboard("https://youtu.be/uhd2160aaaa\r\nhttps://youtu.be/hd720bbbbbb")
				tt.Key(ui.Cmd, ui.KeyV)
				tt.Frame()
				tt.Key(ui.Cmd, ui.KeyJ)
				want := "2160p (4K)"
				if p == planner.Up1080 {
					want = "1080p"
				}
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					tt.Frame()
					if tt.HasText("MP4 · "+want) && tt.HasText("MP4 · 720p") && app.m.quality.Peek() == string(p) {
						return
					}
					time.Sleep(5 * time.Millisecond)
				}
				t.Errorf("missing expected pair %s + 720p, preference=%s, queue length=%d", want, app.m.quality.Peek(), len(mgr.Snapshot()))
			})
		}
	}
}
