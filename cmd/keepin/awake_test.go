package main

import (
	"sync"
	"testing"
)

// fakePower counts the requests made and those not ended.
type fakePower struct {
	mu          sync.Mutex
	asked, open int
	fails       bool
}

func (p *fakePower) ask() func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	if p.fails {
		return nil
	}
	p.open++
	return func() { p.mu.Lock(); p.open--; p.mu.Unlock() }
}

func (p *fakePower) is(t *testing.T, when string, asked, open int) {
	t.Helper()
	if p.asked != asked || p.open != open {
		t.Fatalf("%s: asked %d times, %d open; want %d and %d", when, p.asked, p.open, asked, open)
	}
}

func TestAwakeHoldsOneRequest(t *testing.T) {
	p := &fakePower{}
	a := &awake{ask: p.ask}
	a.set(false)
	p.is(t, "nothing works", 0, 0)
	a.set(true)
	a.set(true)
	p.is(t, "at work", 1, 1)
	a.set(false)
	a.set(false)
	p.is(t, "done", 1, 0)
	a.set(true)
	p.is(t, "at work again", 2, 1)
}

func TestAwakeRequestsAreSeparate(t *testing.T) {
	p := &fakePower{}
	downloads, other := &awake{ask: p.ask}, &awake{ask: p.ask}
	downloads.set(true)
	other.set(true)
	p.is(t, "both", 2, 2)
	other.set(false)
	p.is(t, "the other ended", 2, 1)
	other.set(true)
	downloads.set(false)
	p.is(t, "the downloads ended", 3, 1)
}

func TestAwakeRequestThatFails(t *testing.T) {
	p := &fakePower{fails: true}
	a := &awake{ask: p.ask}
	a.set(true)
	a.set(true)
	p.is(t, "refused", 1, 0)
	a.set(false)
	p.fails = false
	a.set(true)
	p.is(t, "the next time", 2, 1)
}

func TestAwakeEndsAsKeepinCloses(t *testing.T) {
	p := &fakePower{}
	a := &awake{ask: p.ask}
	a.set(true)
	a.close()
	p.is(t, "closed", 1, 0)
	a.set(true) // a job's last word, come late
	p.is(t, "after", 1, 0)
}

// Closing while the system is still being asked neither waits for the answer
// nor leaves the request behind.
func TestAwakeClosedWhileAsking(t *testing.T) {
	p := &fakePower{}
	asking, answer, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	a := &awake{ask: func() func() {
		close(asking)
		<-answer
		return p.ask()
	}}
	go func() { a.set(true); close(done) }()
	<-asking
	a.close()
	close(answer)
	<-done
	p.is(t, "closed", 1, 0)
}

func TestAwakeFromManyGoroutines(t *testing.T) {
	p := &fakePower{}
	a := &awake{ask: p.ask}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for n := range 500 {
				a.set((n+i)%2 == 0)
			}
		})
	}
	wg.Wait()
	a.set(true)
	p.is(t, "at the end", p.asked, 1)
	a.set(false)
	p.is(t, "ended", p.asked, 0)
}
