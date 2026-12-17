// Regression test written by GPT Codex in the review of Phase 1 Revision 2
// (17 December 2026), kept as delivered: a range answer must end cleanly,
// as the preflight's must.

package transfer

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"testing"
)

func TestCodexBodyBoundaries(t *testing.T) {
	for _, scenario := range []string{"valid", "missing-end", "extra-data", "too-short"} {
		t.Run(scenario, func(t *testing.T) {
			data := []byte("12345678")
			srv := rangeServer(t, data, func(w http.ResponseWriter, r *http.Request, first, last int64) bool {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/8", first, last))
				w.WriteHeader(206)
				w.(http.Flusher).Flush()
				out := data[first : last+1]
				if scenario == "too-short" {
					out = out[:len(out)-1]
				}
				w.Write(out)
				if scenario == "extra-data" {
					w.Write([]byte("9"))
				}
				if scenario == "missing-end" {
					w.(http.Flusher).Flush()
					panic(http.ErrAbortHandler)
				}
				return true
			})
			dl := newDL(srv)
			src := Source{URL: srv.URL, Size: 8}
			_, perr := dl.Check(context.Background(), src)
			f := tempFile(t)
			n, err := dl.Fetch(context.Background(), src, f, 0, nil, nil)
			t.Logf("preflight=%v fetch=%v n=%d file_matches=%v", perr, err, n, bytes.Equal(readAll(t, f), data))
			if (perr == nil) != (scenario == "valid") {
				t.Error("unexpected preflight result")
			}
			if err == nil && !bytes.Equal(readAll(t, f), data) {
				t.Error("wrong payload")
			}
			if (err == nil) != (scenario == "valid") {
				t.Error("unexpected download result")
			}
		})
	}
}
