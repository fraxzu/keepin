package fsutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/big"
	"strconv"
	"strings"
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
// and left alone (review P3-R1-01). The key is matched as encoding/json
// matches a struct field, ignoring case, the last one counting. The value
// is read exactly: a whole number is itself, a fraction above 1 counts as
// the next whole one and a fraction below it as the one before, and a
// huge one as math.MaxInt32, so any version above the reader's own reads
// as newer and none below 1 as valid.
func SchemaOf(raw []byte) (int, error) {
	d := json.NewDecoder(bytes.NewReader(TrimBOM(raw)))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return 0, ErrNoSchema
	}
	var v json.RawMessage
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok {
			return 0, ErrNoSchema
		}
		var val json.RawMessage
		if err := d.Decode(&val); err != nil {
			return 0, ErrNoSchema
		}
		if strings.EqualFold(key, "schemaVersion") {
			v = val
		}
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return 0, ErrNoSchema
	}
	if _, err := d.Token(); err != io.EOF {
		return 0, ErrNoSchema // something after the object
	}
	v = bytes.TrimSpace(v)
	if len(v) == 0 || v[0] != '-' && (v[0] < '0' || v[0] > '9') {
		return 0, ErrNoSchema // missing, null, a string or anything else
	}
	f, _, err := big.ParseFloat(string(v), 10, 256, big.ToNearestEven)
	if err != nil {
		// An exponent beyond big.Float's: a valid JSON number that is
		// either huge or next to zero.
		g, gerr := strconv.ParseFloat(string(v), 64)
		if gerr != nil && !errors.Is(gerr, strconv.ErrRange) {
			return 0, ErrNoSchema
		}
		f = big.NewFloat(0)
		if !math.IsInf(g, 0) {
			return 0, nil
		}
		f.SetInf(g < 0)
	}
	// Clamped before it becomes an integer: 1e600000000 is a valid
	// big.Float whose integer would take hundreds of megabytes.
	switch {
	case f.Cmp(big.NewFloat(math.MaxInt32)) >= 0:
		return math.MaxInt32, nil
	case f.Cmp(big.NewFloat(math.MinInt32)) <= 0:
		return math.MinInt32, nil
	case f.Sign() > 0 && f.Cmp(big.NewFloat(1)) < 0:
		return 0, nil // a fraction below 1 is below it, never 1
	}
	n, acc := f.Int64() // toward zero
	switch acc {
	case big.Below: // a positive fraction: up
		n++
	case big.Above: // a negative fraction: down
		n--
	}
	return int(n), nil
}
