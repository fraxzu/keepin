package jobs

import (
	"context"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// Review P2-R1-01: Retry of a job canceled or failed while a decision was
// still the user's asks that decision again; it never makes it, and a job
// whose decisions were all made retries as before.

func silentOptions(t *testing.T) []planner.Option {
	t.Helper()
	o := planner.Options(&platform.Media{Streams: []platform.Stream{
		{ID: "137", Container: "mp4", Width: 1920, Height: 1080, VideoCodec: "avc1.640028", Size: 18000}}})
	if len(o) != 1 || !o[0].NoAudio {
		t.Fatal("the fixture should be a silent video")
	}
	return o
}

func (f *fakeEngine) runs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.order...)
}

func (f *fakeEngine) lookedUp() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.looked...)
}

// A silent job canceled at the consent prompt asks again on Retry, and
// runs once, with AllowNoAudio, only after the user agrees.
func TestRetryAsksSilentConsentAgain(t *testing.T) {
	for _, bulk := range []bool{false, true} {
		f := newFake()
		f.byID = map[string][]planner.Option{"silentaaaaa": silentOptions(t)}
		m := New(f, 1)
		if bulk {
			m.AddLines(link.Lines("https://youtu.be/silentaaaaa"), planner.Auto, "D:/out")
		} else if _, err := m.AddChosen(media("silentaaaaa"), silentOptions(t)[0], "D:/out"); err != nil {
			t.Fatal(err)
		}
		j := waitFor(t, m, "consent prompt", func(js []Job) bool { return js[0].State == NeedsAction && js[0].Silent })[0]
		m.Cancel(j.ID)
		m.Retry(j.ID)
		j = m.Snapshot()[0]
		if j.State != NeedsAction || !j.Silent || j.Attempt != 2 || j.Err != "" {
			t.Fatalf("bulk=%v after Retry = %+v", bulk, j)
		}
		if r := f.runs(); len(r) != 0 {
			t.Fatalf("bulk=%v transferred before consent: %v", bulk, r)
		}
		if err := m.AllowNoAudio(j.ID); err != nil {
			t.Fatal(err)
		}
		f.release <- struct{}{}
		waitFor(t, m, "saved", func(js []Job) bool { return js[0].State == Done })
		f.mu.Lock()
		quiet, runs := f.quiet["silentaaaaa"], len(f.order)
		f.mu.Unlock()
		if !quiet || runs != 1 {
			t.Errorf("bulk=%v AllowNoAudio=%v, runs=%d; want true, 1", bulk, quiet, runs)
		}
		m.Shutdown(context.Background())
	}
}

// Consent given for a job's option holds for that job when its transfer
// fails and is retried; it is not asked twice, and not widened.
func TestRetryKeepsGivenConsent(t *testing.T) {
	f := newFake()
	f.fail["run:silentaaaaa"] = apperr.New(apperr.MediaInvalid, "broken") // a failure that is not the network's
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	j, _ := m.AddChosen(media("silentaaaaa"), silentOptions(t)[0], "D:/out")
	if err := m.AllowNoAudio(j.ID); err != nil {
		t.Fatal(err)
	}
	f.release <- struct{}{}
	waitFor(t, m, "network failure", func(js []Job) bool { return js[0].State == Failed })
	delete(f.fail, "run:silentaaaaa")
	m.Retry(j.ID)
	f.release <- struct{}{}
	waitFor(t, m, "saved", func(js []Job) bool { return js[0].State == Done && js[0].Attempt == 2 })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.quiet["silentaaaaa"] || len(f.order) != 2 {
		t.Errorf("AllowNoAudio=%v runs=%v", f.quiet["silentaaaaa"], f.order)
	}
}

// A bulk video above the quality limit, canceled at its format prompt,
// offers the same formats on Retry; the pick runs once, as picked.
func TestRetryAsksFormatAgain(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	m.AddLines(link.Lines("https://youtu.be/overcapaaaa"), planner.Up480, "D:/out")
	j := waitFor(t, m, "format prompt", func(js []Job) bool { return js[0].State == NeedsAction })[0]
	if len(j.Options) != 3 || j.HasOption || j.Err != apperr.NoFormat {
		t.Fatalf("prompt = %+v", j)
	}
	m.Cancel(j.ID)
	m.Retry(j.ID)
	r := m.Snapshot()[0]
	if r.State != NeedsAction || r.Err != apperr.NoFormat || len(r.Options) != len(j.Options) || r.HasOption {
		t.Fatalf("after Retry = %+v", r)
	}
	if n := len(f.lookedUp()); n != 1 {
		t.Errorf("Retry read the link again: %d lookups", n)
	}
	if err := m.Choose(r.ID, "v720-h264"); err != nil {
		t.Fatal(err)
	}
	f.release <- struct{}{}
	r = waitFor(t, m, "saved", func(js []Job) bool { return js[0].State == Done })[0]
	if r.OptionID != "v720-h264" || len(f.runs()) != 1 {
		t.Errorf("saved %s in %d runs", r.OptionID, len(f.runs()))
	}
}

// A pasted link skipped as Duplicate asks again on Retry while the first
// job is unfinished, and needs neither lookup nor transfer to do so. Once
// the first job is done it is no duplicate any more, as when first pasted.
func TestRetrySkippedDuplicate(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	m.AddLines(link.Lines("https://youtu.be/twiceaaaaaa\nhttps://youtu.be/twiceaaaaaa"), planner.Auto, "D:/out")
	js := waitFor(t, m, "first runs, second asks", func(js []Job) bool {
		return js[0].State == Downloading && js[1].State == NeedsAction && js[1].Duplicate
	})
	dup := js[1].ID
	m.Cancel(dup) // Lewati
	m.Retry(dup)
	j := m.Snapshot()[1]
	if j.State != NeedsAction || !j.Duplicate {
		t.Fatalf("after Retry while the first runs = %+v", j)
	}
	if err := m.Choose(dup, "v720-h264"); err == nil {
		t.Error("a format was set on a job asking about a duplicate")
	}
	if n := len(f.lookedUp()); n != 1 {
		t.Errorf("lookups = %d, want 1", n)
	}
	m.Cancel(dup)
	f.release <- struct{}{}
	waitFor(t, m, "first done", func(js []Job) bool { return js[0].State == Done })
	m.Retry(dup)
	f.release <- struct{}{}
	j = waitFor(t, m, "second done", func(js []Job) bool { return js[1].State == Done })[1]
	if j.Duplicate || j.Attempt != 3 || len(f.runs()) != 2 {
		t.Errorf("second = %+v, runs %v", j, f.runs())
	}
}

// A single choice canceled, then queued again, is not run twice by a
// Retry of the canceled job: Retry asks, and Confirm runs it.
func TestRetryOfChoiceQueuedAgain(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	a, _ := m.AddChosen(media("againaaaaaa"), opt1080, "D:/out")
	waitFor(t, m, "a runs", func(js []Job) bool { return js[0].State == Downloading })
	m.Cancel(a.ID)
	waitFor(t, m, "a canceled", func(js []Job) bool { return js[0].State == Canceled })
	b, err := m.AddChosen(media("againaaaaaa"), opt1080, "D:/out")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, m, "b runs", func(js []Job) bool { return js[1].State == Downloading })
	m.Retry(a.ID)
	if j := m.Snapshot()[0]; j.State != NeedsAction || !j.Duplicate {
		t.Fatalf("Retry beside an equal job = %+v", j)
	}
	m.Confirm(a.ID)
	f.release <- struct{}{}
	f.release <- struct{}{}
	js := waitFor(t, m, "both done", func(js []Job) bool { return count(js, Done) == 2 })
	if js[1].ID != b.ID || len(f.runs()) != 3 {
		t.Errorf("runs = %v, want a, b, a", f.runs())
	}
}

// Confirming a Duplicate whose video still needs a format, after Retry,
// asks for the format next instead of starting.
func TestConfirmThenFormat(t *testing.T) {
	f := newFake()
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	m.AddLines(link.Lines("https://youtu.be/overcapbbbb"), planner.Up480, "D:/out")
	first := waitFor(t, m, "format prompt", func(js []Job) bool { return js[0].State == NeedsAction })[0]
	m.Cancel(first.ID)
	// The same link pasted again is queued and asks for its format too.
	m.AddLines(link.Lines("https://youtu.be/overcapbbbb"), planner.Up480, "D:/out")
	waitFor(t, m, "second prompt", func(js []Job) bool { return len(js) == 2 && js[1].State == NeedsAction })
	m.Retry(first.ID)
	j := m.Snapshot()[0]
	if j.State != NeedsAction || !j.Duplicate {
		t.Fatalf("after Retry = %+v", j)
	}
	// The duplicate question comes first; a format cannot skip it.
	if err := m.Choose(first.ID, "v720-h264"); err == nil {
		t.Fatal("a format was set on a job asking about a duplicate")
	}
	m.Confirm(first.ID)
	j = m.Snapshot()[0]
	if j.State != NeedsAction || j.Duplicate || len(j.Options) != 3 || j.Err != apperr.NoFormat {
		t.Fatalf("after Confirm = %+v", j)
	}
	if r := f.runs(); len(r) != 0 {
		t.Errorf("transfers started: %v", r)
	}
}

// A failed lookup is retried by reading the link again; the decisions it
// leads to are asked as on the first attempt.
func TestRetryAfterFailedLookup(t *testing.T) {
	f := newFake()
	f.byID = map[string][]planner.Option{"silentccccc": silentOptions(t)}
	f.fail["lookup:https://www.youtube.com/watch?v=silentccccc"] = apperr.New(apperr.Unavailable, "gone")
	m := New(f, 1)
	defer m.Shutdown(context.Background())
	m.AddLines(link.Lines("https://youtu.be/silentccccc"), planner.Auto, "D:/out")
	j := waitFor(t, m, "lookup failed", func(js []Job) bool { return js[0].State == Failed })[0]
	delete(f.fail, "lookup:https://www.youtube.com/watch?v=silentccccc")
	m.Retry(j.ID)
	j = waitFor(t, m, "consent prompt", func(js []Job) bool { return js[0].State == NeedsAction })[0]
	if !j.Silent || len(f.lookedUp()) != 2 || len(f.runs()) != 0 {
		t.Fatalf("after Retry = %+v, lookups %v, runs %v", j, f.lookedUp(), f.runs())
	}
}
