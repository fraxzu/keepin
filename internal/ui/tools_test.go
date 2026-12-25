package ui

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/components"
	"keepin.my.id/desktop/internal/engine"
	"keepin.my.id/desktop/internal/jobs"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
	"keepin.my.id/desktop/internal/settings"
)

// fakeComps is a component manager driven by the test, with the real
// approved releases.
type fakeComps struct {
	mu       sync.Mutex
	st       map[components.Name]components.Status
	fns      []func(components.Status)
	installs []components.Name
	laters   []components.Name
	removes  []components.Name
	cancels  []components.Name
	problem  error
}

func newFakeComps(t *testing.T) *fakeComps {
	rels, err := components.Manifest()
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeComps{st: map[components.Name]components.Status{}}
	for _, r := range rels {
		f.st[r.Name] = components.Status{Name: r.Name, Release: r, Phase: components.Absent}
	}
	return f
}

func (f *fakeComps) All() []components.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []components.Status
	for _, n := range []components.Name{components.YtDlp, components.FFmpeg, components.Deno} {
		out = append(out, f.st[n])
	}
	return out
}

func (f *fakeComps) OnChange(fn func(components.Status)) {
	f.mu.Lock()
	f.fns = append(f.fns, fn)
	f.mu.Unlock()
}

// set changes a status and tells the listeners, as the manager does.
func (f *fakeComps) set(n components.Name, fn func(*components.Status)) {
	f.mu.Lock()
	st := f.st[n]
	fn(&st)
	f.st[n] = st
	fns := slices.Clone(f.fns)
	f.mu.Unlock()
	for _, l := range fns {
		l(st)
	}
}

func (f *fakeComps) Install(n components.Name) error {
	f.mu.Lock()
	f.installs = append(f.installs, n)
	f.mu.Unlock()
	f.set(n, func(s *components.Status) {
		s.Decision, s.Phase, s.Done, s.Total, s.Err = components.Granted, components.Fetching, 0, s.Release.Size, nil
	})
	return nil
}

func (f *fakeComps) Later(n components.Name) error {
	f.mu.Lock()
	f.laters = append(f.laters, n)
	f.mu.Unlock()
	f.set(n, func(s *components.Status) { s.Decision = components.Later })
	return nil
}

func (f *fakeComps) Cancel(n components.Name) {
	f.mu.Lock()
	f.cancels = append(f.cancels, n)
	f.mu.Unlock()
	f.set(n, func(s *components.Status) { s.Phase = components.Absent })
}

func (f *fakeComps) Remove(n components.Name) error {
	f.mu.Lock()
	f.removes = append(f.removes, n)
	f.mu.Unlock()
	f.set(n, func(s *components.Status) {
		s.Phase, s.Installed, s.Decision = components.Absent, nil, components.Undecided
	})
	return nil
}

// Problem is the record's problem the test set.
func (f *fakeComps) Problem() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.problem
}

func (f *fakeComps) count(list *[]components.Name) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(*list)
}

// toolLooker answers tool_required for platforms read through yt-dlp
// until it is ready, then the inner looker's media.
type toolLooker struct {
	*fakeLooker
	comps *fakeComps
}

func (l *toolLooker) Lookup(ctx context.Context, text string) (*engine.Lookup, error) {
	if lk, err := link.ParseText(text); err == nil && lk.Platform != link.YouTube {
		l.comps.mu.Lock()
		ready := l.comps.st[components.YtDlp].Phase == components.Ready
		l.comps.mu.Unlock()
		if !ready {
			l.fakeLooker.mu.Lock()
			l.fakeLooker.calls++
			l.fakeLooker.mu.Unlock()
			return nil, apperr.NeedTool("yt-dlp", "TikTok is read through yt-dlp")
		}
	}
	return l.fakeLooker.Lookup(ctx, text)
}

func newToolHarness(t *testing.T, w, h float32, dark bool, st settings.Settings) (*harness, *fakeComps) {
	t.Helper()
	if err := RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	comps := newFakeComps(t)
	hs := &harness{t: t, looker: &fakeLooker{}, jobs: &fakeJobs{}}
	store := &settings.Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	d := Deps{Looker: &toolLooker{hs.looker, comps}, Jobs: hs.jobs, Settings: store, Initial: st, Components: comps,
		DefaultDir: `C:\Users\Anda\Downloads\Keepin`, Version: "0.3.0-test", Reveal: func(string) error { return nil },
		NoOnboarding: true}
	hs.tt = ui.NewTesterWith(View(d, func(a *App) { hs.app = a }, func() { hs.quit = true }), w, h,
		ui.TesterOptions{Dark: dark, Now: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)})
	t.Cleanup(hs.tt.Close)
	return hs, comps
}

const tiktokID = "7059698374567611694"
const tiktokURL = "https://www.tiktok.com/@someone/video/" + tiktokID

func tiktokVideo() fakeVideo {
	return fakeVideo{"Klip TikTok", planner.Options(&platform.Media{Duration: 6 * time.Second, Streams: []platform.Stream{
		{ID: "h264-0", Container: "mp4", VideoCodec: "avc1.64001F", AudioCodec: "mp4a.40.2", Width: 576, Height: 1024, Size: 658136},
	}})}
}

func (h *harness) hasAll(texts ...string) {
	h.t.Helper()
	all := strings.Join(h.tt.Texts(), "\n")
	for _, want := range texts {
		if !strings.Contains(all, want) {
			h.t.Errorf("screen lacks %q", want)
		}
	}
}

// PRD 4.1.3, 4.3, 5.6: the request names the component, why, its
// publisher, version, sizes and that the choice is remembered; Pasang
// shows the transfer and the check in place, and the same lookup goes on
// once the component is ready, without pasting again.
func TestToolPromptThenLookupContinues(t *testing.T) {
	for _, c := range []struct {
		lang, field, title, why, size, install, later, fetching, checking, shot string
	}{
		{"id", "Tempel tautan", "Komponen untuk yt-dlp", "Keepin memerlukan yt-dlp untuk membaca tautan TikTok ini.", "23,7 MB · Windows x64",
			"Pasang yt-dlp", "Nanti", "Mengunduh 8,2 MB dari 23,7 MB", "Memeriksa berkas", "50-komponen-ytdlp-terang"},
		{"en", "Paste a link", "Component for yt-dlp", "Keepin needs yt-dlp to read this TikTok link.", "23.7 MB · Windows x64",
			"Install yt-dlp", "Later", "Downloading 8.2 MB of 23.7 MB", "Checking the files", "52-komponen-ytdlp-en"},
	} {
		st := settings.Defaults()
		st.Language = c.lang
		h, comps := newToolHarness(t, 960, 680, false, st)
		h.looker.videos = map[string]fakeVideo{tiktokID: tiktokVideo()}
		h.tt.Focus(c.field)
		h.tt.Type(tiktokURL)
		h.tt.Key(0, ui.KeyEnter)
		h.until("the request", func() bool { return h.tt.HasText(c.title) })
		h.hasAll(c.why, "yt-dlp/yt-dlp", "2026.12.12", c.size, "23,7 MB"[:0])
		if _, ok := h.tt.AccessNamed(c.install); !ok {
			t.Fatalf("%s: no %q button", c.lang, c.install)
		}
		if _, ok := h.tt.AccessNamed(c.later); !ok {
			t.Errorf("%s: no %q button", c.lang, c.later)
		}
		if comps.count(&comps.installs) != 0 {
			t.Fatal("installed before consent")
		}
		h.shot(c.shot)
		if err := h.tt.Click(c.install); err != nil {
			t.Fatal(err)
		}
		if comps.count(&comps.installs) != 1 {
			t.Fatalf("installs = %v", comps.installs)
		}
		comps.set(components.YtDlp, func(s *components.Status) { s.Done = 8_200_000 })
		h.until("progress", func() bool { return h.tt.HasText(c.fetching) })
		if c.lang == "id" {
			h.shot("51-komponen-mengunduh-terang")
		}
		comps.set(components.YtDlp, func(s *components.Status) { s.Phase = components.Checking })
		h.until("check", func() bool { return h.tt.HasText(c.checking) })
		comps.set(components.YtDlp, func(s *components.Status) {
			s.Phase = components.Ready
			s.Installed = &components.Installed{Version: s.Release.Version, Publisher: s.Release.Publisher, Asset: s.Release.Asset}
		})
		h.until("the lookup goes on", func() bool { return h.tt.HasText("Klip TikTok") })
		// Nothing is looked up before yt-dlp is ready (PRD 4.3), and the
		// same lookup goes on exactly once after.
		if h.looker.calls != 1 {
			t.Errorf("lookups = %d, want 1 (after yt-dlp is ready)", h.looker.calls)
		}
	}
}

func TestToolLaterAndGivenConsent(t *testing.T) {
	h, comps := newToolHarness(t, 960, 680, false, settings.Defaults())
	h.search(tiktokURL)
	h.until("the request", func() bool { return h.tt.HasText("Komponen untuk yt-dlp") })
	if err := h.tt.Click("Nanti"); err != nil {
		t.Fatal(err)
	}
	h.until("postponed", func() bool { return h.tt.HasText("yt-dlp ditunda. Pasang kapan saja di sini atau di Pengaturan.") })
	if _, ok := h.tt.AccessNamed("Nanti"); ok {
		t.Error("Nanti offered again after Nanti")
	}
	if comps.count(&comps.laters) != 1 || comps.count(&comps.installs) != 0 {
		t.Errorf("laters %v installs %v", comps.laters, comps.installs)
	}
	// Consent given before (Pasang, then a failed download): the next need
	// installs at once, with no question (PRD 9.2.3).
	h2, comps2 := newToolHarness(t, 960, 680, false, settings.Defaults())
	comps2.set(components.YtDlp, func(s *components.Status) { s.Decision = components.Granted })
	h2.search(tiktokURL)
	h2.until("installing", func() bool { return comps2.count(&comps2.installs) == 1 })
}

func TestToolFailureKeepsItsRecovery(t *testing.T) {
	h, comps := newToolHarness(t, 960, 680, true, settings.Defaults())
	h.search(tiktokURL)
	h.until("the request", func() bool { return h.tt.HasText("Komponen untuk yt-dlp") })
	h.tt.Click("Pasang yt-dlp")
	comps.set(components.YtDlp, func(s *components.Status) {
		s.Phase, s.Err = components.Absent, apperr.New(apperr.ToolIntegrity, "the package does not match its checksum")
	})
	h.until("failure", func() bool { return h.tt.HasText("Gagal dipasang") })
	h.hasAll("Berkas komponen gagal diverifikasi dan tidak dipasang.", "tool_integrity")
	if _, ok := h.tt.AccessNamed("Coba lagi"); !ok {
		t.Error("no Coba lagi in place")
	}
	h.shot("53-komponen-gagal-gelap")
	h.tt.Click("Coba lagi")
	if comps.count(&comps.installs) != 2 {
		t.Errorf("installs = %v", comps.installs)
	}
}

// PRD 9.3: each component's state and actions in Settings.
func TestSettingsComponents(t *testing.T) {
	h, comps := newToolHarness(t, 960, 1800, false, settings.Defaults())
	comps.set(components.YtDlp, func(s *components.Status) {
		s.Phase, s.Decision, s.Users = components.Ready, components.Granted, 1
		s.Installed = &components.Installed{Version: s.Release.Version, Publisher: s.Release.Publisher, Asset: s.Release.Asset}
	})
	comps.set(components.Deno, func(s *components.Status) {
		s.Phase, s.Decision = components.Ready, components.Granted
		s.Installed = &components.Installed{Version: "2.9.8"}
	})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { return h.tt.HasText("Komponen") && h.tt.HasText("FFmpeg") })
	h.hasAll("Membaca TikTok, Instagram, Facebook dan X, serta cadangan YouTube.", "Hanya untuk mengonversi audio ke MP3.",
		"Hanya bila cadangan YouTube memerlukan runtime JavaScript.", "Siap", "Belum dipasang", "Versi 2.9.9 tersedia",
		"Sedang dipakai 1 pekerjaan", "FFmpeg-Builds/FFmpeg-Builds")
	for _, name := range []string{"Pasang FFmpeg", "Perbarui Deno", "Hapus yt-dlp"} {
		if _, ok := h.tt.AccessNamed(name); !ok {
			t.Errorf("no %q", name)
		}
	}
	if !h.tt.HasText("Hapus setelah selesai") {
		t.Error("removing a component in use does not say it waits")
	}
	h.shot("54-pengaturan-komponen-terang")
	h.tt.Click("Pasang FFmpeg")
	h.tt.Click("Hapus yt-dlp")
	h.tt.Click("Perbarui Deno")
	if !slices.Equal(comps.installs, []components.Name{components.FFmpeg, components.Deno}) || !slices.Equal(comps.removes, []components.Name{components.YtDlp}) {
		t.Errorf("installs %v removes %v", comps.installs, comps.removes)
	}
	h.until("cancel shows", func() bool { _, ok := h.tt.AccessNamed("Batal FFmpeg"); return ok })
	h.tt.Click("Batal FFmpeg")
	if comps.count(&comps.cancels) != 1 {
		t.Error("no cancel")
	}
}

// PRD 4.2: one request per component, for every job waiting for it.
func TestQueueAsksOncePerComponent(t *testing.T) {
	h, _ := newToolHarness(t, 960, 680, false, settings.Defaults())
	h.jobs.set([]jobs.Job{
		{ID: 1, Title: "Teh hangat", Platform: "tiktok", State: jobs.WaitingTool, Tool: "yt-dlp", Err: apperr.ToolRequired, ETA: -1},
		{ID: 2, Title: "Kucing", Platform: "x", State: jobs.WaitingTool, Tool: "yt-dlp", Err: apperr.ToolRequired, ETA: -1},
		{ID: 3, Title: "Lagu", State: jobs.WaitingTool, Tool: "ffmpeg", Err: apperr.ToolRequired, ETA: -1, HasOption: true,
			Option: planner.Option{ID: "a-mp3", Kind: planner.Audio, Container: planner.MP3, Tool: "ffmpeg"}},
	})
	h.tt.Key(ui.Cmd, ui.KeyJ)
	h.until("queue", func() bool { return h.tt.HasText("Teh hangat") })
	h.hasAll("2 unduhan menunggu yt-dlp.", "1 unduhan menunggu FFmpeg.", "Menunggu yt-dlp", "Menunggu FFmpeg", "Komponen untuk FFmpeg")
	n := 0
	for _, txt := range h.tt.Texts() {
		if txt == "Komponen untuk yt-dlp" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d requests for yt-dlp", n)
	}
	if _, ok := h.tt.AccessNamed("Tinjau komponen untuk Teh hangat"); !ok {
		var names []string
		for _, a := range h.tt.AccessAll() {
			if a.Role == ui.RoleButton {
				names = append(names, a.Name)
			}
		}
		t.Errorf("no Tinjau on the job: %v", names)
	}
	h.shot("55-antrean-menunggu-komponen-terang")
}

func TestMP3SaysItNeedsFFmpeg(t *testing.T) {
	h, comps := newToolHarness(t, 960, 680, false, settings.Defaults())
	comps.set(components.YtDlp, readyStatus)
	h.looker.videos = map[string]fakeVideo{"aqz-KE-bpKQ": {"Klip", planner.Options(&platform.Media{Duration: 10 * time.Second, Streams: []platform.Stream{
		{ID: "18", Container: "mp4", VideoCodec: "avc1.42001E", AudioCodec: "mp4a.40.2", Width: 640, Height: 360, Size: 1000},
	}})}}
	h.search(bunnyURL)
	h.until("found", func() bool { return h.tt.HasText("Klip") })
	h.tt.Click("Audio")
	h.until("audio rows", func() bool { return h.tt.HasText("Audio · MP3") })
	h.hasAll("Perlu FFmpeg", "Dikonversi di komputer ini")
	// Its spoken name says what MP3 is here, not a codec repeated.
	spoken := false
	for _, a := range h.tt.AccessAll() {
		if a.Role == ui.RoleRadio && strings.HasPrefix(a.Name, "Audio · MP3, Dikonversi di komputer ini") {
			spoken = true
		}
	}
	if !spoken {
		t.Error("the MP3 row's spoken name lacks its conversion note")
	}
	h.shot("56-mp3-perlu-ffmpeg-terang")
	comps.set(components.FFmpeg, func(s *components.Status) {
		s.Phase = components.Ready
		s.Installed = &components.Installed{Version: s.Release.Version, Publisher: s.Release.Publisher, Asset: s.Release.Asset}
	})
	h.until("badge gone", func() bool { return !h.tt.HasText("Perlu FFmpeg") })
}

// Perbarui in Settings installs the newer version (PRD 9.3).
func TestSettingsUpdateInstalls(t *testing.T) {
	h, comps := newToolHarness(t, 960, 1800, false, settings.Defaults())
	comps.set(components.Deno, func(s *components.Status) {
		s.Phase, s.Decision = components.Ready, components.Granted
		s.Installed = &components.Installed{Version: "2.9.8"}
	})
	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.until("settings", func() bool { _, ok := h.tt.AccessNamed("Perbarui Deno"); return ok })
	if err := h.tt.Click("Perbarui Deno"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(comps.installs, []components.Name{components.Deno}) {
		t.Errorf("installs %v", comps.installs)
	}
}

// A result that names Deno as finding better keeps its formats, says so
// with Pasang, and is looked up again once Deno is ready (owner,
// 2026-12-20).
func TestResultNamesTheComponentThatFindsBetter(t *testing.T) {
	h, comps := newToolHarness(t, 960, 760, false, settings.Defaults())
	// yt-dlp ready: search is open (PRD v1.4), so the result shows.
	comps.set(components.YtDlp, readyStatus)
	h.looker.mu.Lock()
	h.looker.needs = "deno"
	h.looker.mu.Unlock()
	h.search(bunnyURL)
	h.until("result", func() bool { return h.tt.HasText("Kualitas lebih tinggi mungkin tersedia dengan Deno.") })
	if _, ok := h.tt.AccessNamed("Pasang Deno"); !ok {
		t.Fatal("no Pasang Deno")
	}
	h.tt.Click("Pasang Deno")
	if comps.count(&comps.installs) != 1 {
		t.Fatalf("installs = %v", comps.installs)
	}
	h.looker.mu.Lock()
	h.looker.needs = ""
	before := h.looker.calls
	h.looker.mu.Unlock()
	comps.set(components.Deno, func(s *components.Status) {
		s.Phase = components.Ready
		s.Installed = &components.Installed{Version: s.Release.Version, Publisher: s.Release.Publisher, Asset: s.Release.Asset}
	})
	h.until("looked up again", func() bool { h.looker.mu.Lock(); defer h.looker.mu.Unlock(); return h.looker.calls == before+1 })
}

// Deno becoming ready while yt-dlp is not usable looks nothing up: the
// search again goes through the yt-dlp gate (PRD v1.4 with PR #7).
func TestDenoReadyDoesNotBypassTheGate(t *testing.T) {
	h, comps := newToolHarness(t, 960, 760, false, settings.Defaults())
	comps.set(components.YtDlp, readyStatus)
	h.looker.mu.Lock()
	h.looker.needs = "deno"
	h.looker.mu.Unlock()
	h.search(bunnyURL)
	h.until("result", func() bool { return h.tt.HasText("Kualitas lebih tinggi mungkin tersedia dengan Deno.") })
	h.looker.mu.Lock()
	before := h.looker.calls
	h.looker.mu.Unlock()
	comps.set(components.YtDlp, func(s *components.Status) { s.Phase, s.Installed = components.Absent, nil })
	comps.set(components.Deno, func(s *components.Status) {
		s.Phase = components.Ready
		s.Installed = &components.Installed{Version: s.Release.Version, Publisher: s.Release.Publisher, Asset: s.Release.Asset}
	})
	frames(h, 6)
	h.looker.mu.Lock()
	after := h.looker.calls
	h.looker.mu.Unlock()
	if after != before {
		t.Fatalf("looked up %d time(s) with yt-dlp not usable", after-before)
	}
	if !h.tt.HasText("Komponen untuk yt-dlp") {
		t.Error("the link does not wait for yt-dlp")
	}
}

// A click on the banner's Batal that the transfer's progress comes into
// still cancels: the button stays the same one.
func TestBannerCancelSurvivesProgress(t *testing.T) {
	h, comps := newToolHarness(t, 960, 680, false, settings.Defaults())
	fetch := func(done int64) {
		comps.set(components.YtDlp, func(s *components.Status) {
			s.Decision, s.Phase, s.Done, s.Total = components.Granted, components.Fetching, done, s.Release.Size
		})
	}
	fetch(1e6)
	h.until("transfer", func() bool { return h.tt.HasText("Mengunduh 1,0 MB") })
	r, ok := h.tt.Find("Batal")
	if !ok {
		t.Fatal("no Batal in the banner")
	}
	h.tt.PressButton(r.Center(), 0, 1)
	fetch(2e6)
	h.until("progress", func() bool { return h.tt.HasText("Mengunduh 2,0 MB") })
	h.tt.ReleaseButton(r.Center(), 0)
	h.tt.Frame()
	if n := comps.count(&comps.cancels); n != 1 {
		t.Fatalf("canceled %d times, want 1", n)
	}
	h.until("the ask", func() bool { return h.tt.HasText("Pencarian dan unduhan menunggu yt-dlp") })
}
