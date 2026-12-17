package tool

import (
	"strings"
	"sync"
	"testing"
)

func TestLimitedKeepsAtMostMax(t *testing.T) {
	l := &Limited{Max: 10}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); l.Write([]byte("abcd")) }()
	}
	wg.Wait()
	if n := len(l.Bytes()); n != 10 || !l.Overflow() {
		t.Fatalf("kept %d, overflow %v", n, l.Overflow())
	}
	small := &Limited{Max: 10}
	if n, err := small.Write([]byte("hello")); n != 5 || err != nil || small.Overflow() || !strings.EqualFold(string(small.Bytes()), "hello") {
		t.Fatalf("small write: %d %v", n, err)
	}
	if (&ExitError{Code: 2}).Error() != "tool exited with code 2" {
		t.Error("ExitError text")
	}
}
