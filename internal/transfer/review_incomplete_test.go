// Regression tests written by GPT Codex in the independent re-review of
// Phase 1 Revision 1 (17 December 2026), kept as delivered.
// R2-02: one-byte preflight answers cut short.

package transfer

import (
	"context"
	"net/http"
	"testing"
)

func TestReviewIncompleteProbe(t *testing.T) {
	srv := rangeServer(t, testData(100), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", "bytes 99-99/100")
		w.Header().Set("Content-Length", "2")
		w.WriteHeader(206)
		w.Write([]byte("A"))
		return true
	})
	_, err := newDL(srv).Check(context.Background(), Source{URL: srv.URL, Size: 100})
	if err == nil {
		t.Fatal("preflight accepted a truncated 206 with contradictory Content-Length")
	}
}

func TestReviewIncompleteChunkedProbe(t *testing.T) {
	srv := rangeServer(t, testData(100), func(w http.ResponseWriter, r *http.Request, a, b int64) bool {
		w.Header().Set("Content-Range", "bytes 99-99/100")
		w.WriteHeader(206)
		w.Write([]byte("A"))
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler) // Close without the final chunk.
	})
	_, err := newDL(srv).Check(context.Background(), Source{URL: srv.URL, Size: 100})
	if err == nil {
		t.Fatal("preflight accepted a 206 missing the final chunk")
	}
}
