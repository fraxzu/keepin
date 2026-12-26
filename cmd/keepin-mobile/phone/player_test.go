package phone

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

// While a seek is on its way the position is where it goes, whatever the
// phone last told; another player's events are not this one's.
func TestPlayerPositionFollowsTheSeek(t *testing.T) {
	p := &Player{View: &mygo.PluginView{ID: 4}, call: func(string, any) error { return nil }}
	var got []PlayerState
	told := func(s PlayerState) { got = append(got, s) }
	p.receive([]byte(`{"id":3,"ready":true}`), told)
	p.receive([]byte(`{"id":4,"ready":true,"playing":true,"picture":true,"width":1080,"height":1920,"positionMs":1500,"durationMs":12000,"seek":0}`), told)
	p.Seek(9 * time.Second)
	p.receive([]byte(`{"id":4,"ready":true,"positionMs":1750,"durationMs":12000,"seek":0}`), told)
	p.receive([]byte(`{"id":4,"ready":true,"positionMs":9020,"durationMs":12000,"seek":1}`), told)
	p.receive([]byte(`{"id":4,"failed":"decode","seek":1}`), told)
	if len(got) != 4 {
		t.Fatalf("heard %d events", len(got))
	}
	if s := got[0]; !s.Ready || !s.Playing || !s.Picture || s.Width != 1080 || s.Height != 1920 || s.Position != 1500*time.Millisecond || s.Duration != 12*time.Second {
		t.Errorf("state %+v", s)
	}
	if got[1].Position != 9*time.Second || got[2].Position != 9020*time.Millisecond {
		t.Errorf("positions %v and %v", got[1].Position, got[2].Position)
	}
	if got[3].Failed != PlayDecode {
		t.Errorf("failure %q", got[3].Failed)
	}
}

// Orders reach the phone in their order, and of many seeks waiting only the
// newest.
func TestPlayerOrders(t *testing.T) {
	var mu sync.Mutex
	var got []order
	held, release := make(chan struct{}, 1), make(chan struct{})
	p := &Player{View: &mygo.PluginView{ID: 4}, call: func(method string, args any) error {
		mu.Lock()
		got = append(got, args.(order))
		first := len(got) == 1
		mu.Unlock()
		if first {
			held <- struct{}{}
			<-release
		}
		return nil
	}}
	p.Play()
	<-held
	for i := range 50 {
		p.Seek(time.Duration(i) * time.Second)
	}
	p.Pause()
	p.Seek(time.Minute)
	p.SetMuted(true)
	close(release)
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		p.mu.Lock()
		done := !p.sending
		p.mu.Unlock()
		if done {
			break
		}
	}
	mu.Lock()
	defer mu.Unlock()
	want := []order{{ID: 4, Do: "play"}, {ID: 4, Do: "seek", MS: 49000, N: 50}, {ID: 4, Do: "pause"}, {ID: 4, Do: "seek", MS: 60000, N: 51}, {ID: 4, Do: "mute", On: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("orders %+v, want %+v", got, want)
	}
}
