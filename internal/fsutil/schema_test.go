package fsutil

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

// The schema is read alone, whatever shape the rest of the file has
// (review P3-R1-01).
func TestSchemaOfReadsOnlyTheVersion(t *testing.T) {
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"schemaVersion":1,"components":{}}`, 1},
		{`{"schemaVersion":1.0}`, 1},
		{"\xef\xbb\xbf" + `{"schemaVersion":1}`, 1},
		{`{"schemaVersion":2,"components":[{"name":"yt-dlp"}]}`, 2},
		{`{"schemaVersion":2,"components":"elsewhere","more":{"a":[1,2]}}`, 2},
		{`{"components":null, "schemaVersion" : 3 }`, 3},
		{`{"schemaVersion":1.5}`, 2},
		{`{"schemaVersion":2e3}`, 2000},
		{`{"schemaVersion":1e999}`, math.MaxInt32},
		{`{"schemaVersion":1e999999999999}`, math.MaxInt32},
		{`{"schemaVersion":1.0000000000000001}`, 2},
		{`{"schemaVersion":1e-999999999999}`, 0},
		{`{"schemaVersion":1e600000000}`, math.MaxInt32},
		{`{"schemaVersion":-1e600000000}`, math.MinInt32},
		{`{"schemaVersion":2147483646.5}`, math.MaxInt32},
		{`{"schemaVersion":-1e999999999999}`, math.MinInt32},
		{`{"schemaVersion":0}`, 0},
		{`{"schemaVersion":-0}`, 0},
		{`{"schemaVersion":0.5}`, 0},
		{`{"schemaVersion":-4}`, -4},
		{`{"schemaVersion":-4.5}`, -5},
		{`{"schemaVersion":-1e999}`, math.MinInt32},
		// matched as encoding/json matches a field: any case, the last one
		{`{"SchemaVersion":2}`, 2},
		{`{"SCHEMAVERSION":3,"components":[]}`, 3},
		{`{"schemaVersion":1,"SchemaVersion":2}`, 2},
		{`{"schemaVersion":2,"schemaversion":1}`, 1},
		{`{"schema\u0056ersion":2}`, 2},
		{" \r\n\t{\"schemaVersion\" :\n 2 } \n", 2},
		{`{"schemaVersion":2,"schemaVersion":null}`, 2},
		{`{"schemaVersion":null,"SchemaVersion":3,"schemaversion":null}`, 3},
		// read exactly, whatever the number of digits
		{`{"schemaVersion":1.` + strings.Repeat("0", 80) + `1}`, 2},
		{`{"schemaVersion":0.` + strings.Repeat("9", 80) + `}`, 0},
		{`{"schemaVersion":1.` + strings.Repeat("0", 80) + `}`, 1},
		{`{"schemaVersion":15e-1}`, 2},
		{`{"schemaVersion":100E-2}`, 1},
		{`{"schemaVersion":0.1e1}`, 1},
		{`{"schemaVersion":0.01e+2}`, 1},
		{`{"schemaVersion":25e-1}`, 3},
		{`{"schemaVersion":-15e-1}`, -2},
		{`{"schemaVersion":0e999999999999}`, 0},
		{`{"schemaVersion":2147483647}`, math.MaxInt32},
		{`{"schemaVersion":2147483648}`, math.MaxInt32},
		{`{"schemaVersion":9999999999}`, math.MaxInt32},
		{`{"schemaVersion":1` + strings.Repeat("0", 400) + `e-400}`, 1},
		{`{"schemaVersion":1e-400}`, 0},
	} {
		got, err := SchemaOf([]byte(tc.body))
		if err != nil || got != tc.want {
			t.Errorf("%s: %d, %v; want %d", tc.body, got, err, tc.want)
		}
	}
	for _, body := range []string{
		``, `null`, `[]`, `[{"schemaVersion":2}]`, `"x"`, `{`, `{"schemaVersion":2`,
		`{}`, `{"schemaVersion":null}`, `{"schemaVersion":"2"}`, `{"schemaVersion":true}`,
		`{"schemaVersion":[2]}`, `{"schemaVersion":{"major":2}}`,
		`{"schemaVersion":2} x`, `{"schemaVersion":2}{}`, `{"schemaVersion":-}`, `{"schemaVersion":+2}`,
		`{"schemaVersion":.5}`, `{"schemaVersion":01}`, `{"schemaVersion":2,}`, `{"schema":2}`,
	} {
		if _, err := SchemaOf([]byte(body)); !errors.Is(err, ErrNoSchema) {
			t.Errorf("%q: %v", body, err)
		}
	}
}

// Reading the schema takes time linear in the number's length: a file of
// millions of digits does not hold up the start (second review of
// Revision 2).
func TestSchemaOfIsLinear(t *testing.T) {
	for _, body := range []string{
		`{"schemaVersion":` + strings.Repeat("1", 3_000_000) + `}`,
		`{"schemaVersion":1.` + strings.Repeat("0", 3_000_000) + `1}`,
		`{"schemaVersion":0.` + strings.Repeat("0", 3_000_000) + `1e3000001}`,
	} {
		start := time.Now()
		v, err := SchemaOf([]byte(body))
		if took := time.Since(start); took > time.Duration(5*slowdown)*time.Second { // linear: < 0.1 s; quadratic was 10 s
			t.Errorf("%d bytes took %v", len(body), took)
		}
		if err != nil || v < 1 {
			t.Errorf("%.40s…: %d, %v", body, v, err)
		}
	}
}
