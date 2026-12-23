package i18n

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"keepin.my.id/desktop/internal/apperr"
)

func TestLanguages(t *testing.T) {
	var codes []string
	for _, l := range Languages() {
		codes = append(codes, string(l.Lang))
		if Parse(string(l.Lang)) != l.Lang || Parse(strings.ToUpper(string(l.Lang))) != l.Lang || Name(l.Lang) != l.Name || l.Name == "" {
			t.Errorf("%s: read as %s, named %q", l.Lang, Parse(string(l.Lang)), Name(l.Lang))
		}
		if l.Lang == ID || l.Lang == EN {
			continue
		}
		if _, err := os.Stat("lang_" + string(l.Lang) + ".go"); err != nil || len(l.texts) == 0 {
			t.Errorf("%s has no texts registered: %v", l.Lang, err)
		}
	}
	if want := []string{"id", "en", "es", "ru", "hi", "pt-BR", "zh-CN"}; !slices.Equal(codes, want) {
		t.Errorf("languages %q, want %q", codes, want)
	}
	files, _ := os.ReadDir(".")
	for _, f := range files {
		if code, ok := strings.CutPrefix(f.Name(), "lang_"); ok && !slices.Contains(codes, strings.TrimSuffix(code, ".go")) {
			t.Errorf("%s is of no language registered", f.Name())
		}
	}
}

// Every translation is of a text there is and can stand in for it.
// TranslationsComplete makes a missing one a failure.
func TestTranslations(t *testing.T) {
	for _, k := range Keys() {
		if err := Check(T(EN, k), T(ID, k)); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	for _, l := range Languages()[2:] {
		for k, text := range l.texts {
			e, ok := catalog[k]
			if !ok {
				t.Errorf("%s: no text has the key %q", l.Lang, k)
			} else if err := Check(e[1], text); err != nil {
				t.Errorf("%s: %s: %v", l.Lang, k, err)
			}
		}
		missing := slices.DeleteFunc(Keys(), func(k string) bool { return l.texts[k] != "" })
		slices.Sort(missing)
		if len(missing) > 0 && TranslationsComplete {
			t.Errorf("%s lacks %d texts: %q", l.Lang, len(missing), missing)
		} else if len(missing) > 0 {
			t.Logf("%s lacks %d of %d texts", l.Lang, len(missing), len(catalog))
		}
	}
}

func TestCheck(t *testing.T) {
	for _, c := range []struct {
		en, text string
		ok       bool
	}{
		{"%s of %s", "%s de %s", true},
		{"%s formats", "Formatos: %s", true},
		{"%d of %s", "%[2]s 中的 %[1]d", true},
		{"%d of %s", "%s de %d", false},
		{"%s of %s", "%s", false},
		{"Queue", "Cola %d", false},
		{"55%% of %d", "%d, 55%%", true},
		{"Queue", " ", false},
		{"Queue", "", false},
		{"Queue", "Cola ", false},
		{"Queue", " Cola", false},
		{", ", "，", true},
		{", ", ", ", true},
	} {
		if err := Check(c.en, c.text); (err == nil) != c.ok {
			t.Errorf("Check(%q, %q) = %v", c.en, c.text, err)
		}
	}
}

// Decimals, dates and times follow the language, and a text it lacks reads
// in English, never in Indonesian.
func TestFurtherLanguages(t *testing.T) {
	day := time.Date(2026, 12, 5, 21, 7, 0, 0, time.UTC)
	for _, c := range []struct {
		lang         Lang
		decimal, day string
	}{{ID, "8,2", "5 Desember 2026"}, {EN, "8.2", "5 December 2026"}, {ES, "8,2", "diciembre"}, {RU, "8,2", "декабря"},
		{HI, "8.2", "दिसंबर"}, {PT, "8,2", "dezembro"}, {ZH, "8.2", "2026年12月5日"}} {
		if got := Size(c.lang, 8_200_000); !strings.HasPrefix(got, c.decimal) {
			t.Errorf("%s: %q", c.lang, got)
		}
		if got := Speed(c.lang, 8_200_000); !strings.HasPrefix(got, c.decimal) {
			t.Errorf("%s: %q", c.lang, got)
		}
		if got := Day(c.lang, day); !strings.Contains(got, c.day) {
			t.Errorf("%s: %q", c.lang, got)
		}
	}
	if TimeOfDay(ID, day) != "21.07" || TimeOfDay(EN, day) != "21:07" {
		t.Errorf("%q, %q", TimeOfDay(ID, day), TimeOfDay(EN, day))
	}
	bare := Language{Lang: "xx", Name: "Bare", texts: map[string]string{"nav.queue": "X"}}
	languages = append(languages, bare)
	defer func() { languages = languages[:len(languages)-1] }()
	if T("xx", "nav.queue") != "X" || T("xx", "nav.history") != "History" || Translated("xx", "nav.history") != "" ||
		Error("xx", apperr.Offline) != apperr.Message(apperr.Offline, "en") {
		t.Errorf("%q, %q, %q", T("xx", "nav.queue"), T("xx", "nav.history"), Error("xx", apperr.Offline))
	}
	for _, l := range []Lang{ID, EN} {
		for _, c := range append(apperr.Codes(), "no_such_code") {
			if got, want := Error(l, c), apperr.Message(c, string(l)); got != want {
				t.Errorf("%s, %s: %q, want %q", l, c, got, want)
			}
		}
	}
	if Error(ES, "no_such_code") != Error(ES, apperr.Internal) {
		t.Error("an unknown code reads otherwise than an internal failure")
	}
}
