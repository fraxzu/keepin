package fsutil

import (
	"errors"
	"math"
	"testing"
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
