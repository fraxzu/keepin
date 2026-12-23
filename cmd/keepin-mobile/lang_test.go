package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"keepin.my.id/desktop/internal/i18n"
)

// sourceText is a text the app's code gives tr or trf.
type sourceText struct {
	// ID are its Indonesian texts: more than one tell that the English one
	// stands for several, which one translation then has to serve.
	ID    []string `json:"id"`
	EN    string   `json:"en"`
	Text  string   `json:"text"` // the translation, "" while there is none
	Where []string `json:"where"`
}

// sourceTexts reads the texts of the app from its source, by the English one.
func sourceTexts(t *testing.T) map[string]*sourceText {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	set, out := token.NewFileSet(), map[string]*sourceText{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if fn, ok := n.(*ast.FuncDecl); ok && (fn.Name.Name == "tr" || fn.Name.Name == "trf") {
				return false
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fn, ok := call.Fun.(*ast.Ident)
			if !ok || fn.Name != "tr" && fn.Name != "trf" {
				return true
			}
			at := set.Position(call.Pos())
			where := fmt.Sprintf("%s:%d", name, at.Line)
			var texts [2]string
			for i := range texts {
				lit, ok := call.Args[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					t.Errorf("%s: %s takes its texts written out", where, fn.Name)
					return true
				}
				texts[i], _ = strconv.Unquote(lit.Value)
			}
			id, en := texts[0], texts[1]
			if err := i18n.Check(en, id); err != nil {
				t.Errorf("%s: %v", where, err)
			}
			// As many verbs as values, and none where nothing is put in.
			if made := fmt.Sprintf(en, make([]any, len(call.Args)-2)...); strings.Contains(made, "MISSING") || strings.Contains(made, "EXTRA") {
				t.Errorf("%s: %q does not take %d values", where, en, len(call.Args)-2)
			}
			s := out[en]
			if s == nil {
				s = &sourceText{EN: en}
				out[en] = s
			}
			if !slices.Contains(s.ID, id) {
				s.ID = append(s.ID, id)
			}
			s.Where = append(s.Where, where)
			return true
		})
	}
	if len(out) < 200 {
		t.Fatalf("only %d texts found", len(out))
	}
	return out
}

// Every translation is of a text the app shows and can stand in for it.
// i18n.TranslationsComplete makes a missing one a failure.
func TestTranslations(t *testing.T) {
	texts := sourceTexts(t)
	for _, l := range i18n.Languages()[2:] {
		have, ok := translations[l.Lang]
		if !ok {
			t.Errorf("%s has no texts registered", l.Name)
		}
		for en, text := range have {
			if texts[en] == nil {
				t.Errorf("%s: the app has no text %q", l.Lang, en)
			}
			if err := i18n.Check(en, text); err != nil {
				t.Errorf("%s: %v", l.Lang, err)
			}
		}
		missing := slices.DeleteFunc(slices.Sorted(maps.Keys(texts)), func(en string) bool { return have[en] != "" })
		if len(missing) > 0 && i18n.TranslationsComplete {
			t.Errorf("%s lacks %d texts: %q", l.Lang, len(missing), missing)
		} else if len(missing) > 0 {
			t.Logf("%s lacks %d of %d texts", l.Lang, len(missing), len(texts))
		}
	}
}

// TestWriteTexts writes every text of both apps, with its translation where
// there is one, for a translator: KEEPIN_LANG is the language's code, and
// KEEPIN_TEXTS the JSON file to write.
func TestWriteTexts(t *testing.T) {
	code, out := os.Getenv("KEEPIN_LANG"), os.Getenv("KEEPIN_TEXTS")
	if code == "" || out == "" {
		t.Skip("set KEEPIN_LANG to a language's code and KEEPIN_TEXTS to a file")
	}
	l := i18n.Lang(code)
	if i18n.Parse(code) != l {
		t.Fatalf("%q is not one of Keepin's languages", code)
	}
	type entry struct {
		Key  string `json:"key"`
		ID   string `json:"id"`
		EN   string `json:"en"`
		Text string `json:"text"`
	}
	var list struct {
		Lang    i18n.Lang     `json:"lang"`
		Name    string        `json:"name"`
		Shared  []entry       `json:"internal/i18n"`
		Android []*sourceText `json:"cmd/keepin-mobile"`
	}
	list.Lang, list.Name = l, i18n.Name(l)
	keys := i18n.Keys()
	slices.Sort(keys)
	for _, k := range keys {
		list.Shared = append(list.Shared, entry{k, i18n.T(i18n.ID, k), i18n.T(i18n.EN, k), i18n.Translated(l, k)})
	}
	texts := sourceTexts(t)
	for _, en := range slices.Sorted(maps.Keys(texts)) {
		texts[en].Text = translations[l][en]
		list.Android = append(list.Android, texts[en])
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	e := json.NewEncoder(f)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if err := e.Encode(list); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d shared and %d Android texts in %s", len(list.Shared), len(list.Android), out)
}

// What Keepin words itself follows the language. The cases hold however the
// translations grow: a text without one reads in English.
func TestTextsInFurtherLanguages(t *testing.T) {
	t.Cleanup(func() { setLang("id") })
	now := time.Date(2026, 12, 24, 9, 5, 0, 0, time.Local)
	then := time.Date(2026, 12, 5, 21, 7, 0, 0, time.Local)
	for _, c := range []struct{ lang, day, clock, count, decimal string }{
		{"id", "5 Desember 2026", "21.07", "3 unduhan aktif", "1,5"},
		{"en", "5 December 2026", "21:07", "3 active downloads", "1.5"},
		{"es", "diciembre", "21:07", "3", "1,5"},
		{"ru", "декабря", "21:07", "3", "1,5"},
		{"hi", "दिसंबर", "21:07", "3", "1.5"},
		{"pt-BR", "dezembro", "21:07", "3", "1,5"},
		{"zh-CN", "2026年12月5日", "21:07", "3", "1.5"},
	} {
		setLang(c.lang)
		if got := []string{dayName(then, now), clock(then), countText(3), size(1_500_000_000)}; !strings.Contains(got[0], c.day) ||
			got[1] != c.clock || !strings.Contains(got[2], c.count) || !strings.HasPrefix(got[3], c.decimal) {
			t.Errorf("%s: %q, want %+v", c.lang, got, c)
		}
		if got := dayName(now, now); got != tr("Hari ini", "Today") {
			t.Errorf("%s: today is %q", c.lang, got)
		}
		if got, want := reportText("DNS gagal\nyt-dlp · gagal"), tr("gagal", "failed"); got != "DNS "+want+"\nyt-dlp · "+want {
			t.Errorf("%s: %q", c.lang, got)
		}
		if got := trf("tanpa terjemahan %d", "without a translation %d", 7); c.lang != "id" && got != "without a translation 7" {
			t.Errorf("%s: %q", c.lang, got)
		}
	}
}

// Settings lists every language in its own name; one chosen shows at once, in
// Android's own part too, and is kept.
func TestLanguageChoice(t *testing.T) {
	p := &fakePhone{}
	a, tt := start(t, t.TempDir(), &fakeEngine{}, p)
	t.Cleanup(func() { setLang("id") })
	shows(tt, pageSettings, a)
	label := "Bahasa"
	for _, l := range i18n.Languages()[1:] {
		click(t, tt, label)
		settled(t, tt, l.Name)
		if b, ok := tt.AccessByRole(ui.RoleRadio, l.Name); !ok || b.Checked {
			t.Errorf("%s in the list: %+v, %v", l.Name, b, ok)
		}
		if b, _ := tt.AccessByRole(ui.RoleRadio, i18n.Name(lang())); !b.Checked {
			t.Errorf("%s is not the one marked", i18n.Name(lang()))
		}
		click(t, tt, l.Name)
		setting := tr("Bahasa", "Language")
		until(t, tt, l.Name, func() bool {
			return lang() == l.Lang && tt.HasExactText(tr("Pengaturan", "Settings")) && tt.HasText(l.Name)
		})
		p.mu.Lock()
		pause := p.texts.Pause
		p.mu.Unlock()
		if a.prefs.Peek().Language != string(l.Lang) || pause != tr("Jeda", "Pause") {
			t.Errorf("%s: kept %q, Android's part says %q", l.Name, a.prefs.Peek().Language, pause)
		}
		label = setting
	}
}
