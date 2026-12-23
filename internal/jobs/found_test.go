package jobs

import (
	"context"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/link"
	"keepin.my.id/desktop/internal/planner"
	"keepin.my.id/desktop/internal/platform"
)

// Found hears of each job's media once: at the choice, or once a pasted
// line was read. It may be slow without holding up the queue.
func TestFoundTellsOfTheMedia(t *testing.T) {
	f := newFake()
	m := New(f, 2)
	defer m.Shutdown(context.Background())
	type found struct{ key, id string }
	heard, hold := make(chan found, 8), make(chan struct{})
	m.Found = func(j Job, md *platform.Media) { heard <- found{j.Key, md.ID}; <-hold }
	defer close(hold)
	if _, err := m.AddChosen(media("aaaaaaaaaa1"), opt1080, "D:/out"); err != nil {
		t.Fatal(err)
	}
	m.AddLines(link.Lines("https://www.youtube.com/watch?v=aaaaaaaaaa2"), planner.Up1080, "D:/out")
	waitFor(t, m, "both running", func(js []Job) bool { return count(js, Downloading) == 2 })
	want := map[string]string{}
	for _, j := range m.Snapshot() {
		want[j.Key] = j.MediaID
	}
	for range 2 {
		select {
		case g := <-heard:
			if id, ok := want[g.key]; !ok || (id != "" && id != g.id) {
				t.Errorf("heard %v, want one of %v", g, want)
			}
			delete(want, g.key)
		case <-time.After(3 * time.Second):
			t.Fatal("not told of the media")
		}
	}
	select {
	case g := <-heard:
		t.Errorf("told again: %v", g)
	case <-time.After(50 * time.Millisecond):
	}
}
