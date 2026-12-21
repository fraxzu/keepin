package fsutil

// Written by the third independent review of Revision 2: SchemaOf against
// an exact big.Rat reference and against encoding/json, with fixed seeds
// so a failure repeats.

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func referenceSchema(num string) int {
	r, ok := new(big.Rat).SetString(num)
	if !ok {
		panic("bad " + num)
	}
	var res *big.Int
	if r.IsInt() {
		res = new(big.Int).Set(r.Num())
	} else {
		// floor
		q := new(big.Int).Div(r.Num(), r.Denom()) // Euclidean: floor for positive denom
		if r.Sign() > 0 {
			if r.Cmp(big.NewRat(1, 1)) < 0 {
				res = big.NewInt(0)
			} else {
				res = q.Add(q, big.NewInt(1))
			}
		} else {
			res = q
		}
	}
	if res.Cmp(big.NewInt(math.MaxInt32)) > 0 {
		return math.MaxInt32
	}
	if res.Cmp(big.NewInt(math.MinInt32)) < 0 {
		return math.MinInt32
	}
	return int(res.Int64())
}

func genNum(rng *rand.Rand) string {
	var b strings.Builder
	if rng.Intn(2) == 0 {
		b.WriteByte('-')
	}
	switch rng.Intn(6) {
	case 0:
		b.WriteByte('0')
	case 1:
		b.WriteByte(byte('1' + rng.Intn(9)))
	default:
		b.WriteByte(byte('1' + rng.Intn(9)))
		n := rng.Intn(12)
		for i := 0; i < n; i++ {
			b.WriteByte(byte('0' + rng.Intn(10)))
		}
	}
	if rng.Intn(2) == 0 {
		b.WriteByte('.')
		n := 1 + rng.Intn(12)
		for i := 0; i < n; i++ {
			d := rng.Intn(10)
			if rng.Intn(3) == 0 {
				d = 0
			}
			b.WriteByte(byte('0' + d))
		}
	}
	if rng.Intn(2) == 0 {
		b.WriteByte("eE"[rng.Intn(2)])
		switch rng.Intn(3) {
		case 0:
			b.WriteByte('-')
		case 1:
			b.WriteByte('+')
		}
		for i := rng.Intn(4); i > 0; i-- {
			b.WriteByte('0')
		}
		fmt.Fprintf(&b, "%d", rng.Intn(25))
	}
	return b.String()
}

func TestSchemaNumberMatchesExactReference(t *testing.T) {
	rng := rand.New(rand.NewSource(20261219))
	fixed := []string{"0", "-0", "0.0", "-0.0", "1", "-1", "0.5", "-0.5", "1.0", "1.5", "0.999999999999", "1.000000000001",
		"2147483647", "2147483648", "-2147483648", "-2147483649", "2147483646.5", "2147483647.0", "2147483647.000001",
		"-2147483647.5", "-2147483648.0", "-2147483648.5", "21474836470e-1", "21474836471e-1", "214748364699e-2",
		"-21474836480e-1", "-21474836481e-1", "0.2147483648e10", "0.2147483647e10", "9.99999999999e9", "1e10", "1e9",
		"-1e10", "-1e9", "1E+00", "1e-00", "0e-5", "0.0001e4", "0.00012e4", "12e-1", "10e-1", "100e-2", "1000000000000e-12",
		"1000000000001e-12", "-1000000000001e-12", "999999999999999999999999e-24", "0.000e100", "5e-1", "-5e-1"}
	cases := append([]string{}, fixed...)
	for i := 0; i < 100000; i++ {
		cases = append(cases, genNum(rng))
	}
	bad := 0
	for _, num := range cases {
		want := referenceSchema(num)
		got, err := SchemaOf([]byte(`{"schemaVersion":` + num + `}`))
		if err != nil || got != want {
			bad++
			if bad < 30 {
				t.Errorf("%s: got %d %v want %d", num, got, err, want)
			}
		}
	}
	t.Logf("%d cases, %d mismatches", len(cases), bad)
}

func TestSchemaNumberHugeExponents(t *testing.T) {
	for _, tc := range []struct {
		n    string
		want int
	}{
		{"1e999999999", math.MaxInt32}, {"1e1000000000", math.MaxInt32}, {"1e0000000000000000001", 10},
		{"1e-999999999", 0}, {"-1e-999999999", -1}, {"-1e-1000000000", -1}, {"1e-0000000000000000001", 0},
		{"0.0e99999999999999", 0}, {"-0e-99999999999", 0},
		{"1" + strings.Repeat("0", 2000) + "e-1999", 10},
		{"1" + strings.Repeat("0", 2000) + "e-2000", 1},
		{"1" + strings.Repeat("0", 2000) + "1e-2000", 11},
		{"0." + strings.Repeat("0", 2000) + "5e2001", 5},
		{"0." + strings.Repeat("0", 2000) + "5e2002", 50},
		{"0." + strings.Repeat("0", 2000) + "5e2000", 0},
		{"-0." + strings.Repeat("0", 2000) + "5e2000", -1},
		{"1e000000000000000000000000000009", 1000000000},
		{"1e00000000000000000000000000010", math.MaxInt32},
		{"2e-000000000000000000001", 0},
	} {
		got, err := SchemaOf([]byte(`{"schemaVersion":` + tc.n + `}`))
		if err != nil || got != tc.want {
			n := tc.n
			if len(n) > 60 {
				n = n[:30] + "..." + n[len(n)-20:]
			}
			t.Errorf("%s: %d %v want %d", n, got, err, tc.want)
		}
	}
}

func TestSchemaKeyMatchesEncodingJSON(t *testing.T) {
	rng := rand.New(rand.NewSource(20261219))
	variants := []string{"schemaVersion", "SchemaVersion", "SCHEMAVERSION", "schemaversion", "\u017fchemaVer\u017fion",
		"schemaVersion ", "schema_version", "sChEmAvErSiOn", "schemaVersio\u006e", `schema\u0056ersion`, "schemaVersionX"}
	bad := 0
	for i := 0; i < 50000; i++ {
		var parts []string
		for j := rng.Intn(5); j > 0; j-- {
			k := variants[rng.Intn(len(variants))]
			var v string
			switch rng.Intn(3) {
			case 0:
				v = "null"
			default:
				v = fmt.Sprint(rng.Intn(9) + 1)
			}
			parts = append(parts, fmt.Sprintf(`"%s":%s`, k, v))
		}
		body := "{" + strings.Join(parts, ",") + "}"
		var s struct{ SchemaVersion int }
		s.SchemaVersion = -777
		if err := json.Unmarshal([]byte(body), &s); err != nil {
			t.Fatal(body, err)
		}
		got, err := SchemaOf([]byte(body))
		if s.SchemaVersion == -777 {
			if err == nil {
				bad++
				t.Errorf("%s: got %d want ErrNoSchema", body, got)
			}
			continue
		}
		if err != nil || got != s.SchemaVersion {
			bad++
			if bad < 20 {
				t.Errorf("%s: got %d %v want %d", body, got, err, s.SchemaVersion)
			}
		}
	}
}

func TestSchemaOfLargeInputsAreQuick(t *testing.T) {
	big1 := `{"schemaVersion":1` + strings.Repeat("7", 8<<20) + `.` + strings.Repeat("3", 8<<20) + `e-` + strings.Repeat("0", 8<<20) + `16777215}`
	big2 := `{"schemaVersion":1e` + strings.Repeat("9", 8<<20) + `}`
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i < 400000; i++ {
		fmt.Fprintf(&b, `"k%d":[1,{"a":"b"}],"SchemaVersion":null,`, i)
	}
	b.WriteString(`"schemaVersion":2}`)
	big3 := b.String()
	big4 := `{"schemaVersion":0.` + strings.Repeat("0", 16<<20) + `1e16777217}`
	for i, s := range []string{big1, big2, big3, big4} {
		start := time.Now()
		got, err := SchemaOf([]byte(s))
		took := time.Since(start)
		t.Logf("input %d (%d MB): %d %v in %v", i+1, len(s)>>20, got, err, took)
		if err != nil || took > time.Duration(60*slowdown)*time.Second { // linear: < 1 s; the old quadratic reading: minutes
			t.Errorf("input %d: %d %v in %v", i+1, got, err, took)
		}
	}
}
