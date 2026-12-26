//go:build windows

package hostfs

import "testing"

func TestHasDecoder(t *testing.T) {
	if !hasDecoder("H264") {
		t.Skip("no Media Foundation here")
	}
	if hasDecoder("XQZ9") {
		t.Error("a decoder for a codec that does not exist")
	}
	t.Logf("H.265: %v, AV1: %v", PlaysH265(), hasDecoder("AV01"))
}
