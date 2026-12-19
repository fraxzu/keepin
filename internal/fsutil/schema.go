package fsutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strconv"
)

// ErrNoSchema marks a state file that is not a JSON object with a numeric
// schemaVersion: it is damaged, whatever else it holds.
var ErrNoSchema = errors.New("fsutil: not a JSON object with a numeric schemaVersion")

// TrimBOM drops the UTF-8 byte order mark editors such as Notepad may
// write; JSON does not allow it, and it is not damage.
func TrimBOM(raw []byte) []byte {
	return bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
}

// SchemaOf reads only the schemaVersion of a JSON state file, before
// anything else in it is decoded: a newer Keepin may give every other
// member another shape, and the file must still be recognised as newer
// and left alone (review P3-R1-01). A fractional version counts as the
// next whole one and a huge one as math.MaxInt32, so any version above
// the reader's own reads as newer.
func SchemaOf(raw []byte) (int, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(TrimBOM(raw), &top); err != nil || top == nil {
		return 0, ErrNoSchema
	}
	v := bytes.TrimSpace(top["schemaVersion"])
	if len(v) == 0 || v[0] != '-' && (v[0] < '0' || v[0] > '9') {
		return 0, ErrNoSchema // missing, null, a string or anything else
	}
	var n json.Number
	if err := json.Unmarshal(v, &n); err != nil {
		return 0, ErrNoSchema
	}
	f, err := strconv.ParseFloat(string(n), 64)
	switch {
	case err != nil && !errors.Is(err, strconv.ErrRange):
		return 0, ErrNoSchema
	case f >= math.MaxInt32:
		return math.MaxInt32, nil
	case f <= math.MinInt32:
		return math.MinInt32, nil
	}
	return int(math.Ceil(f)), nil
}
