package main

import "sync"

// awake holds at most one request to the system to stay awake. ask makes the
// request and returns what ends it, nil if there is nothing to end. One that
// fails is not made again until the next time it is wanted.
type awake struct {
	ask func() (release func())

	mu           sync.Mutex
	want, closed bool
	held, busy   bool
	release      func()
}

// set makes the request, or ends it, from any goroutine. The system is called
// without the lock, as that waits for the main thread, which may be in here
// too. A call made meanwhile only leaves what it wants to the one at work.
func (a *awake) set(on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.want = on && !a.closed
	if a.busy {
		return
	}
	a.busy = true
	for a.want != a.held {
		a.held = a.want
		on, release := a.held, a.release
		a.mu.Unlock()
		if on {
			release = a.ask()
		} else if release != nil {
			release()
		}
		a.mu.Lock()
		a.release = release
	}
	a.busy = false
}

// close ends the request for good, as Keepin closes.
func (a *awake) close() {
	a.mu.Lock()
	a.closed = true
	a.mu.Unlock()
	a.set(false)
}
