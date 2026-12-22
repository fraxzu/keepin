package phone

import (
	"encoding/json"

	"github.com/egoist/mygo"
)

// LinkField is the one Android URL editor in a Keepin window. Edits and
// programmatic replacements can cross in transit between the two UI threads.
type LinkField struct {
	View     *mygo.PluginView
	revision int64
	off      func()
}

func NewLinkField(w *mygo.Window, edit func(string, bool)) (*LinkField, error) {
	v, err := mygo.NewPluginView(w, "keepin.link", nil)
	if err != nil {
		return nil, err
	}
	f := &LinkField{View: v}
	f.off = mygo.Native(id).On("linkEdited", func(data []byte) {
		f.receive(data, edit)
	})
	return f, nil
}

func (f *LinkField) receive(data []byte, edit func(string, bool)) {
	var e struct {
		ID       int
		Revision int64
		Text     string
		Submit   bool
	}
	if json.Unmarshal(data, &e) == nil && e.ID == f.View.ID && e.Revision == f.revision {
		edit(e.Text, e.Submit)
	}
}

func (f *LinkField) Update(text string, busy bool) {
	f.revision++
	args := map[string]any{"id": f.View.ID, "revision": f.revision, "text": text, "busy": busy}
	go func() { _ = call("link", args) }()
}

func (f *LinkField) Close() {
	f.off()
	f.View.Destroy()
}
