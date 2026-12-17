// Package i18n holds Keepin's interface strings in Indonesian and English
// and the formats of sizes, speeds and durations in each. It is part of
// the shared core: the Windows UI and a later Android UI read the same
// catalog.
package i18n

import (
	"fmt"
	"math"
	"strings"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

// Lang is an interface language.
type Lang string

const (
	ID Lang = "id"
	EN Lang = "en"
)

// Parse returns the language of a setting, Indonesian by default.
func Parse(s string) Lang {
	if strings.EqualFold(s, "en") {
		return EN
	}
	return ID
}

// T returns the string of key in lang. A missing key returns the key
// itself, which tests catch (TestCatalogComplete).
func T(lang Lang, key string) string {
	e, ok := catalog[key]
	if !ok {
		return key
	}
	if lang == EN {
		return e[1]
	}
	return e[0]
}

// F formats the string of key with args.
func F(lang Lang, key string, args ...any) string {
	return fmt.Sprintf(T(lang, key), args...)
}

// Error returns the user's sentence for an error code (PRD 11).
func Error(lang Lang, code apperr.Code) string {
	return apperr.Message(code, string(lang))
}

// number formats v with one decimal in the language's style: 3,2 in
// Indonesian, 3.2 in English.
func number(lang Lang, v float64, decimals int) string {
	s := fmt.Sprintf("%.*f", decimals, v)
	if lang == ID {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// Size formats a byte count in decimal megabytes (PRD 12.1: 1 MB = 10^6
// bytes): "124 MB", "8,2 MB", "512 KB".
func Size(lang Lang, n int64) string {
	switch {
	case n >= 10_000_000_000:
		return number(lang, float64(n)/1e9, 1) + " GB"
	case n >= 100_000_000:
		return fmt.Sprintf("%d MB", int64(math.Round(float64(n)/1e6)))
	case n >= 1_000_000:
		return number(lang, float64(n)/1e6, 1) + " MB"
	case n >= 1000:
		return fmt.Sprintf("%d KB", int64(math.Round(float64(n)/1e3)))
	}
	return fmt.Sprintf("%d B", n)
}

// Speed formats bytes per second: "3,2 MB/dtk", "3.2 MB/s".
func Speed(lang Lang, bps float64) string {
	unit := "/dtk"
	if lang == EN {
		unit = "/s"
	}
	if bps >= 1e6 {
		return number(lang, bps/1e6, 1) + " MB" + unit
	}
	return fmt.Sprintf("%d KB%s", int64(math.Round(bps/1e3)), unit)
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
