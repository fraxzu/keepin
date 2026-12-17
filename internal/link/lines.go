package link

import (
	"strings"

	"keepin.my.id/desktop/internal/apperr"
)

// Line is one non-empty line of a pasted text, numbered as it was pasted.
type Line struct {
	// No is the line's number in the pasted text, from 1, counting empty
	// lines too, so the user finds it where they pasted it.
	No   int
	Text string
	// Link is the line's recognized link, when OK.
	Link Link
	// Problem is why the line holds no single usable link: invalid_link
	// for a line without one or with several, unsupported for a domain
	// Keepin does not read. Empty when the line is OK.
	Problem apperr.Code
	// Several marks a line with more than one URL: "put one link per
	// line" (PRD 4.2).
	Several bool
}

// OK reports whether the line holds one recognized link.
func (l Line) OK() bool { return l.Problem == "" }

// Lines splits a pasted text into its non-empty lines, as PRD 4.2 asks:
// CRLF and LF both end a line, spaces around a line go, empty lines are
// skipped but still counted in the numbers.
func Lines(text string) []Line {
	var out []Line
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if t == "" {
			continue
		}
		l := Line{No: i + 1, Text: t}
		switch urls := FindURLs(t); len(urls) {
		case 0:
			l.Problem = apperr.InvalidLink
		case 1:
			parsed, err := Parse(urls[0])
			if err != nil {
				l.Problem = apperr.CodeOf(err)
			} else {
				l.Link = parsed
			}
		default:
			l.Problem = apperr.InvalidLink
			l.Several = true
		}
		out = append(out, l)
	}
	return out
}

// IsBulk reports whether a pasted text takes the bulk flow: at least two
// of its lines hold a URL, supported or not. One link with a caption of
// several lines stays a single link (PRD 4.2).
func IsBulk(lines []Line) bool {
	n := 0
	for _, l := range lines {
		if l.Several || len(FindURLs(l.Text)) > 0 {
			n++
		}
	}
	return n >= 2
}
