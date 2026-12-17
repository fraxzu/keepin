package i18n

import (
	"strings"
	"testing"
	"time"
)

func TestCatalogComplete(t *testing.T) {
	for _, k := range Keys() {
		e := catalog[k]
		if strings.TrimSpace(e[0]) == "" || strings.TrimSpace(e[1]) == "" {
			t.Errorf("%s lacks a translation: %q", k, e)
		}
		if strings.Count(e[0], "%") != strings.Count(e[1], "%") {
			t.Errorf("%s: the two languages take different arguments: %q", k, e)
		}
	}
	if T(EN, "nav.queue") != "Queue" || T(ID, "nav.queue") != "Antrean" {
		t.Fatal("lookup")
	}
}

func TestFormats(t *testing.T) {
	cases := []struct{ got, want string }{
		{Size(ID, 124_000_000), "124 MB"},
		{Size(ID, 8_200_000), "8,2 MB"},
		{Size(EN, 8_200_000), "8.2 MB"},
		{Size(ID, 512_000), "512 KB"},
		{Size(ID, 23_700_000_000), "23,7 GB"},
		{Speed(ID, 3_200_000), "3,2 MB/dtk"},
		{Speed(EN, 3_200_000), "3.2 MB/s"},
		{Speed(EN, 640_000), "640 KB/s"},
		{Clock(18 * time.Second), "00:18"},
		{Clock(634 * time.Second), "10:34"},
		{Clock(2*time.Hour + 5*time.Second), "2:00:05"},
		{Percent(55, 100), "55%"},
		{Percent(1, 0), ""},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if Parse("EN") != EN || Parse("") != ID || Parse("fr") != ID {
		t.Error("Parse")
	}
}
