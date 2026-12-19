package fsutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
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
// matches a struct field: ignoring case, the last one counting, and a
// null changing nothing. The value is read exactly, in time linear in its
// length: a whole number is itself, a fraction above 1 counts as the next
// whole one, a fraction below 1 as the whole one below it, and anything
// beyond the int32 range as its end, so any version above the reader's
// own reads as newer and none below 1 as valid.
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
		if strings.EqualFold(key, "schemaVersion") && string(bytes.TrimSpace(val)) != "null" {
			v = val
		}
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return 0, ErrNoSchema
	}
	if _, err := d.Token(); err != io.EOF {
		return 0, ErrNoSchema // something after the object
	}
	return schemaNumber(string(bytes.TrimSpace(v)))
}

// schemaNumber reads a JSON number as SchemaOf describes, from its
// digits alone.
func schemaNumber(s string) (int, error) {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intEnd := 0
	for intEnd < len(s) && isDigit(s[intEnd]) {
		intEnd++
	}
	if intEnd == 0 || intEnd > 1 && s[0] == '0' {
		return 0, ErrNoSchema // also missing, a string, a literal or a nested value
	}
	digits, point := s[:intEnd], intEnd // the value is 0.digits × 10^point
	rest := s[intEnd:]
	if strings.HasPrefix(rest, ".") {
		end := 1
		for end < len(rest) && isDigit(rest[end]) {
			end++
		}
		if end == 1 {
			return 0, ErrNoSchema
		}
		digits += rest[1:end]
		rest = rest[end:]
	}
	if rest != "" {
		if rest[0] != 'e' && rest[0] != 'E' {
			return 0, ErrNoSchema
		}
		exp := rest[1:]
		expNeg := strings.HasPrefix(exp, "-")
		exp = strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(exp, "-"), "+"), "0")
		for i := 0; i < len(exp); i++ {
			if !isDigit(exp[i]) {
				return 0, ErrNoSchema
			}
		}
		if len(rest) < 2 || strings.Trim(rest[1:], "+-") == "" {
			return 0, ErrNoSchema
		}
		e := 0
		if len(exp) > 9 {
			e = 1 << 30 // beyond any number of digits a state file holds, and a 32-bit int
		} else if exp != "" {
			e, _ = strconv.Atoi(exp)
		}
		if expNeg {
			e = -e
		}
		point += e
	}
	// Leading zeros carry nothing; with only zeros the value is 0.
	lead := 0
	for lead < len(digits) && digits[lead] == '0' {
		lead++
	}
	digits, point = digits[lead:], point-lead
	if digits == "" {
		return 0, nil
	}
	if point > 10 { // at least 10^10, beyond int32
		if neg {
			return math.MinInt32, nil
		}
		return math.MaxInt32, nil
	}
	var whole int64
	if point > 0 {
		head := digits
		if len(head) > point {
			head = head[:point]
		}
		for i := 0; i < point; i++ {
			c := byte('0')
			if i < len(head) {
				c = head[i]
			}
			whole = whole*10 + int64(c-'0')
		}
	}
	frac := point < 0 || len(digits) > point && strings.Trim(digits[max(point, 0):], "0") != ""
	switch {
	case !neg && frac && whole == 0:
		// a fraction below 1 is below it, never 1
	case !neg && frac:
		whole++
	case neg && frac:
		whole = -whole - 1
	case neg:
		whole = -whole
	}
	return int(max(min(whole, math.MaxInt32), math.MinInt32)), nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
