package i18n

import "keepin.my.id/desktop/internal/apperr"

// more are the texts, Indonesian and English, that numbers, dates and
// names are put into. A language that needs another order numbers the
// arguments: "%[3]d年%[2]s%[1]d日".
var more = map[string][2]string{
	// Amounts, their number written by number.
	"size.gb":  {"%s GB", "%s GB"},
	"size.mb":  {"%s MB", "%s MB"},
	"size.kb":  {"%s KB", "%s KB"},
	"size.b":   {"%s B", "%s B"},
	"speed.mb": {"%s MB/dtk", "%s MB/s"},
	"speed.kb": {"%s KB/dtk", "%s KB/s"},

	// A day is its number, the month's name as it reads in that date, and
	// the year; a time of day is the hour and the minute.
	"date.day":   {"%d %s %d", "%d %s %d"},
	"time.clock": {"%02d.%02d", "%02d:%02d"},
	"month.1":    {"Januari", "January"},
	"month.2":    {"Februari", "February"},
	"month.3":    {"Maret", "March"},
	"month.4":    {"April", "April"},
	"month.5":    {"Mei", "May"},
	"month.6":    {"Juni", "June"},
	"month.7":    {"Juli", "July"},
	"month.8":    {"Agustus", "August"},
	"month.9":    {"September", "September"},
	"month.10":   {"Oktober", "October"},
	"month.11":   {"November", "November"},
	"month.12":   {"Desember", "December"},

	// Between the parts of what a screen reader reads.
	"list.comma": {", ", ", "},

	// The default folder, as Windows names it.
	"dest.default": {"Unduhan › Keepin", "Downloads › Keepin"},

	// Accessible names of buttons repeated per line or component.
	"bulk.fix.of":    {"Perbaiki Baris %d", "Fix Line %d"},
	"bulk.ignore.of": {"Abaikan Baris %d", "Ignore Line %d"},
	"tool.cancel.of": {"Batal %s", "Cancel %s"},
	"tool.update.of": {"Perbarui %s", "Update %s"},
	"tool.repair.of": {"Perbaiki %s", "Repair %s"},
	"tool.remove.of": {"Hapus %s", "Remove %s"},
}

// The catalog also holds more, and the sentence of every error code under
// "error.<code>".
func init() {
	add := func(key string, e [2]string) {
		if _, ok := catalog[key]; ok {
			panic("i18n: " + key + " is in the catalog twice")
		}
		catalog[key] = e
	}
	for key, e := range more {
		add(key, e)
	}
	for _, c := range apperr.Codes() {
		add("error."+string(c), [2]string{apperr.Message(c, "id"), apperr.Message(c, "en")})
	}
}
