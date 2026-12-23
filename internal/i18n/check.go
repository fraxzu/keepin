package i18n

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var verb = regexp.MustCompile(`%(?:\[(\d+)\])?([-+# 0]*[\d.]*)([a-zA-Z%])`)

// verbs returns the formatting verb of each argument text takes, by the
// argument's number from 1.
func verbs(text string) map[int]string {
	out, next := map[int]string{}, 1
	for _, m := range verb.FindAllStringSubmatch(text, -1) {
		if m[3] == "%" {
			continue
		}
		if m[1] != "" {
			next, _ = strconv.Atoi(m[1])
		}
		out[next] = m[2] + m[3]
		next++
	}
	return out
}

// Check reports what keeps text from standing in for the English en: no
// text, other formatting verbs or in another order (unless numbered, as
// %[2]s), or space at an end where en has none. Tests of both apps use it.
func Check(en, text string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("no text for %q", en)
	}
	want, got := verbs(en), verbs(text)
	if len(want) != len(got) {
		return fmt.Errorf("%q takes %d arguments, %q takes %d", text, len(got), en, len(want))
	}
	for i, v := range want {
		if got[i] != v {
			return fmt.Errorf("argument %d is %%%s in %q but %%%s in %q", i, got[i], text, v, en)
		}
	}
	if strings.TrimLeft(text, " \t\n") != text && strings.TrimLeft(en, " \t\n") == en {
		return fmt.Errorf("%q starts with space, %q does not", text, en)
	}
	if strings.TrimRight(text, " \t\n") != text && strings.TrimRight(en, " \t\n") == en {
		return fmt.Errorf("%q ends with space, %q does not", text, en)
	}
	return nil
}
