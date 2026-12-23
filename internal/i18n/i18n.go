// Package i18n holds Keepin's interface strings and the formats of sizes,
// speeds, dates and durations in each language. Indonesian and English
// stand side by side in the catalog; each further language is one file
// (lang_<code>.go) and shows the English text where it lacks its own. It
// is part of the shared core: the Windows UI shows this catalog, and the
// Android UI its formats and errors.
package i18n

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// T returns the string of key in lang, the English one where a language
// lacks it. A missing key returns the key itself, which tests catch
// (TestCatalogComplete).
func T(lang Lang, key string) string {
	e, ok := catalog[key]
	if !ok {
		return key
	}
	l := of(lang)
	if l.Lang == ID {
		return e[0]
	}
	if s := l.texts[key]; s != "" {
		return s
	}
	return e[1]
}

// Translated returns lang's own text of key, "" where T falls back to
// English.
func Translated(lang Lang, key string) string {
	switch e := catalog[key]; lang {
	case ID:
		return e[0]
	case EN:
		return e[1]
	}
	return of(lang).texts[key]
}

// F formats the string of key with args.
func F(lang Lang, key string, args ...any) string {
	return fmt.Sprintf(T(lang, key), args...)
}

// Error returns the user's sentence for an error code (PRD 11).
func Error(lang Lang, code apperr.Code) string {
	if !apperr.Known(code) {
		code = apperr.Internal
	}
	return T(lang, "error."+string(code))
}

// number formats v with decimals in the language's style: 3,2 in
// Indonesian, 3.2 in English.
func number(lang Lang, v float64, decimals int) string {
	s := strconv.FormatFloat(v, 'f', decimals, 64)
	if of(lang).comma {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// Size formats a byte count in decimal megabytes (PRD 12.1: 1 MB = 10^6
// bytes): "124 MB", "8,2 MB", "512 KB".
func Size(lang Lang, n int64) string {
	switch {
	case n >= 10_000_000_000:
		return Gigabytes(lang, n)
	case n >= 100_000_000:
		return F(lang, "size.mb", number(lang, math.Round(float64(n)/1e6), 0))
	case n >= 1_000_000:
		return F(lang, "size.mb", number(lang, float64(n)/1e6, 1))
	case n >= 1000:
		return F(lang, "size.kb", number(lang, math.Round(float64(n)/1e3), 0))
	}
	return F(lang, "size.b", number(lang, float64(n), 0))
}

// Gigabytes formats a byte count in decimal gigabytes: "23,7 GB".
func Gigabytes(lang Lang, n int64) string {
	return F(lang, "size.gb", number(lang, float64(n)/1e9, 1))
}

// Speed formats bytes per second: "3,2 MB/dtk", "3.2 MB/s".
func Speed(lang Lang, bps float64) string {
	if bps >= 1e6 {
		return F(lang, "speed.mb", number(lang, bps/1e6, 1))
	}
	return F(lang, "speed.kb", number(lang, math.Round(bps/1e3), 0))
}

// Day writes the date of t: "5 Maret 2026".
func Day(lang Lang, t time.Time) string {
	return F(lang, "date.day", t.Day(), T(lang, "month."+strconv.Itoa(int(t.Month()))), t.Year())
}

// TimeOfDay writes the hour and minute of t: "15.04" in Indonesian,
// "15:04" in English.
func TimeOfDay(lang Lang, t time.Time) string {
	return F(lang, "time.clock", t.Hour(), t.Minute())
}

// Clock formats a duration as mm:ss, or h:mm:ss from an hour.
func Clock(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	if s < 0 {
		s = 0
	}
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

// Percent formats a fraction as a whole percentage: "55%".
func Percent(done, total int64) string {
	if total <= 0 {
		return ""
	}
	return fmt.Sprintf("%d%%", int(float64(done)/float64(total)*100))
}

// Keys reports every key of the catalog, for tests.
func Keys() []string {
	keys := make([]string, 0, len(catalog))
	for k := range catalog {
		keys = append(keys, k)
	}
	return keys
}
