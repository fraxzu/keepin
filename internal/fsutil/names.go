// Package fsutil holds the portable file naming rules of Keepin's results
// (PRD 10.2): safe file names from titles, which follow Windows' rules,
// the strictest of the target systems, and an exclusive claim on a final
// name so nothing is overwritten. It uses package os alone and is part of
// the shared core; the OS-specific side of storage is in package hostfs.
package fsutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxNameRunes bounds a file name's base, so that the full path stays
// well within what Windows tools handle.
const maxNameRunes = 120

// maxNameBytes bounds it too: Android's file systems take names of 255
// bytes, of which Claim's " (9999)" and the extension need some.
const maxNameBytes = 240

// reserved are the device names Windows reserves, with or without an
// extension (https://learn.microsoft.com/windows/win32/fileio/naming-a-file).
var reserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM0": true, "COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"COM¹": true, "COM²": true, "COM³": true,
	"LPT0": true, "LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
	"LPT¹": true, "LPT²": true, "LPT³": true,
	"CONIN$": true, "CONOUT$": true,
}

// SafeName turns a title into a Windows file name base (without
// extension). Characters Windows forbids become spaces or look-alikes,
// trailing dots and spaces go, device names get a suffix, and long titles
// are cut on a character boundary. An empty result becomes fallback.
func SafeName(title, fallback string) string {
	var b strings.Builder
	for _, r := range title {
		switch {
		case r == '/' || r == '\\' || r == '|':
			b.WriteRune('-')
		case r == ':':
			b.WriteRune('-')
		case r == '"':
			b.WriteRune('\'')
		case r == '<' || r == '>' || r == '*' || r == '?':
			b.WriteRune(' ')
		case r < 0x20 || r == 0x7F || unicode.Is(unicode.Cc, r):
			b.WriteRune(' ')
		case r == utf8.RuneError:
			b.WriteRune(' ')
		case unicode.Is(unicode.Cf, r) && r != 0x200D: // invisible format chars, keep ZWJ for emoji
			continue
		default:
			b.WriteRune(r)
		}
	}
	name := strings.Join(strings.Fields(b.String()), " ")
	if utf8.RuneCountInString(name) > maxNameRunes {
		runes := []rune(name)
		name = strings.TrimSpace(string(runes[:maxNameRunes]))
	}
	if len(name) > maxNameBytes {
		cut := maxNameBytes
		for !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut]
	}
	name = strings.TrimRight(name, ". ")
	name = strings.TrimLeft(name, " ")
	if name == "" {
		name = fallback
	}
	stem, _, _ := strings.Cut(name, ".")
	if reserved[strings.ToUpper(strings.TrimRight(stem, " "))] {
		name += "_"
	}
	return name
}

// Claim creates a new, empty file named base+ext in dir, never replacing
// one: when the name is taken it tries "base (2)ext", "base (3)ext", and so
// on. The returned path is the claimed name, which the caller replaces
// with the finished result, or removes on failure.
func Claim(dir, base, ext string) (string, error) {
	for i := 1; i < 10000; i++ {
		name := base + ext
		if i > 1 {
			name = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		p := filepath.Join(dir, name)
		f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			f.Close()
			return p, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("fsutil: no free name for %q in %s", base+ext, dir)
}
