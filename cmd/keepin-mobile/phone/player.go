package phone

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// PlayerState is what a Player last told of its file.
type PlayerState struct {
	// Ready tells that Duration is known and Play works at once.
	Ready, Playing, Ended bool
	// Picture tells that the file has a video, and Drawn that some of it is
	// on the screen.
	Picture, Drawn bool
	Width, Height  int
	Muted          bool
	// Busy tells that Android gave the sound to another app, such as a call,
	// so that Play did nothing.
	Busy bool
	// Back tells that the user went back, which leaves what the player is in.
	Back               bool
	Position, Duration time.Duration
	// Failed is why the file does not play, one of the codes below.
	Failed string
}

// Source is what a Player plays: a saved file, or a video at its HTTPS
// address with what the server there asks for.
type Source struct {
	Path    string            `json:"path,omitempty"`
	Address string            `json:"address,omitempty"`
	Header  map[string]string `json:"header,omitempty"`
}

// Codes of PlayerState.Failed.
const (
	PlayMissing = "missing" // the file is gone
	PlayOpen    = "open"    // it cannot be read, or does not come
	PlayDecode  = "decode"  // Android has no decoder for it, or it is damaged
	PlayPicture = "picture" // its sound plays, its picture does not
)

// Player plays one saved file or streams one video with Android's MediaPlayer (KeepinPlayer.kt).
// It pauses by itself when Keepin goes out of sight, when headphones are
// pulled out and when another app takes the sound. Its methods are called on
// the window's thread and do not wait.
type Player struct {
	View *mygo.PluginView
	off  func()
	call func(method string, args any) error

	// seeks numbers the seeks asked for and wanted is where the last one
	// goes: until the phone is there, the position is wanted.
	seeks  int64
	wanted time.Duration

	mu      sync.Mutex
	waiting []order
	sending bool
}

// order is what the phone is asked to do with a player.
type order struct {
	ID int    `json:"id"`
	Do string `json:"do"`
	On bool   `json:"on"`
	MS int64  `json:"ms"`
	N  int64  `json:"n"`
}

// NewPlayer opens src in a view of the window, paused. told
// hears of its state on the window's thread, about four times a second while
// it plays.
func NewPlayer(w *mygo.Window, src Source, told func(PlayerState)) (*Player, error) {
	v, err := mygo.NewPluginView(w, "keepin.player", src)
	if err != nil {
		return nil, err
	}
	p := &Player{View: v, call: call}
	p.off = mygo.Native(id).On("player", func(data []byte) { p.receive(data, told) })
	return p, nil
}

func (p *Player) receive(data []byte, told func(PlayerState)) {
	var e struct {
		ID int
		PlayerState
		PositionMS, DurationMS int64
		Seek                   int64
	}
	if json.Unmarshal(data, &e) != nil || e.ID != p.View.ID {
		return
	}
	s := e.PlayerState
	s.Position, s.Duration = time.Duration(e.PositionMS)*time.Millisecond, time.Duration(e.DurationMS)*time.Millisecond
	if e.Seek < p.seeks {
		s.Position = p.wanted
	}
	told(s)
}

func (p *Player) Play()            { p.send(order{Do: "play"}) }
func (p *Player) Pause()           { p.send(order{Do: "pause"}) }
func (p *Player) SetMuted(on bool) { p.send(order{Do: "mute", On: on}) }

func (p *Player) Seek(to time.Duration) {
	p.seeks++
	p.wanted = to
	p.send(order{Do: "seek", MS: to.Milliseconds(), N: p.seeks})
}

// Close stops the file and frees what plays it.
func (p *Player) Close() {
	p.off()
	p.send(order{Do: "close"})
	p.View.Destroy()
}

// send hands the orders to the phone one after another, as a call of its own
// for each could overtake the one before. Of the seeks still waiting, as a
// finger drags the slider, only the last counts.
func (p *Player) send(o order) {
	o.ID = p.View.ID
	p.mu.Lock()
	defer p.mu.Unlock()
	if n := len(p.waiting); n > 0 && o.Do == "seek" && p.waiting[n-1].Do == "seek" {
		p.waiting[n-1] = o
		return
	}
	p.waiting = append(p.waiting, o)
	if !p.sending {
		p.sending = true
		go p.deliver()
	}
}

func (p *Player) deliver() {
	for {
		p.mu.Lock()
		if len(p.waiting) == 0 {
			p.sending = false
			p.mu.Unlock()
			return
		}
		o := p.waiting[0]
		p.waiting = p.waiting[1:]
		p.mu.Unlock()
		_ = p.call("player", o)
	}
}
