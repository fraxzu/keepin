package phone

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestLinkEditsAreScopedToCurrentReplacement(t *testing.T) {
	f := &LinkField{View: &mygo.PluginView{ID: 3}, revision: 2}
	calls := 0
	edit := func(text string, submit bool) {
		calls++
		if text != "current" || !submit {
			t.Fatal("wrong edit")
		}
	}
	f.receive([]byte(`{"id":3,"revision":1,"text":"replaced","submit":true}`), edit)
	f.receive([]byte(`{"id":1,"revision":2,"text":"other window"}`), edit)
	f.receive([]byte(`{"id":3,"revision":2,"text":"current","submit":true}`), edit)
	if calls != 1 {
		t.Fatalf("callbacks %d", calls)
	}
}
