package i18n

import "strings"

// Lang is an interface language, by its BCP 47 code: the value of
// settings.json's language.
type Lang string

const (
	ID Lang = "id"
	EN Lang = "en"
	ES Lang = "es"
	RU Lang = "ru"
	HI Lang = "hi"
	PT Lang = "pt-BR"
	ZH Lang = "zh-CN"
)

// Language is a language the interface can show.
type Language struct {
	Lang Lang
	// Name is its name in itself, as the language choice lists it.
	Name string
	// comma tells that decimals are written 3,2 rather than 3.2.
	comma bool
	// texts are its texts by catalog key (lang_<code>.go). Indonesian and
	// English have none here: catalog holds both.
	texts map[string]string
}

// languages is the one place a language is registered, in the order the
// language choice shows. The first is the default.
var languages = []Language{
	{ID, "Bahasa Indonesia", true, nil},
	{EN, "English", false, nil},
	{ES, "Español", true, spanish},
	{RU, "Русский", true, russian},
	{HI, "हिन्दी", false, hindi},
	{PT, "Português (Brasil)", true, portuguese},
	{ZH, "简体中文", false, chinese},
}

// TranslationsComplete makes the tests of both apps fail for every text a
// language lacks. While it is false they only count them, and the app
// shows the English text.
const TranslationsComplete = false

// Languages returns the languages of the interface, in the order to show.
func Languages() []Language { return append([]Language(nil), languages...) }

// Parse returns the language of a setting, Indonesian by default.
func Parse(s string) Lang {
	for _, l := range languages {
		if strings.EqualFold(s, string(l.Lang)) {
			return l.Lang
		}
	}
	return languages[0].Lang
}

// of returns lang's entry, Indonesian's for a language there is none of.
func of(lang Lang) *Language {
	for i := range languages {
		if languages[i].Lang == lang {
			return &languages[i]
		}
	}
	return &languages[0]
}

// Name returns the name of lang in itself.
func Name(lang Lang) string { return of(lang).Name }
