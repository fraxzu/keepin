package main

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/i18n"
)

// language is the interface's language: the queue's goroutines word the
// notification while the window shows the same.
var language atomic.Value

func setLang(code string) { language.Store(i18n.Parse(code)) }

func lang() i18n.Lang {
	l, _ := language.Load().(i18n.Lang)
	return i18n.Parse(string(l))
}

// translations are the app's texts in the further languages, by the English
// text (lang_<code>.go). The formats, dates and errors are i18n's.
var translations = map[i18n.Lang]map[string]string{
	i18n.ES: spanish,
	i18n.RU: russian,
	i18n.HI: hindi,
	i18n.PT: portuguese,
	i18n.ZH: chinese,
}

// tr picks the text of the language shown: the English one where a further
// language has none. Both are written out at the call, where the tests and
// the translators' list find them.
func tr(id, en string) string {
	l := lang()
	if l == i18n.ID {
		return id
	}
	if t := translations[l][en]; t != "" {
		return t
	}
	return en
}

// trf is tr with values put in. A text is one sentence with its values, not
// pieces around them, as languages order them apart.
func trf(id, en string, args ...any) string { return fmt.Sprintf(tr(id, en), args...) }

// size words n bytes, a phone's free space in gigabytes.
func size(n int64) string {
	if n < 1e9 {
		return i18n.Size(lang(), n)
	}
	return i18n.Gigabytes(lang(), n)
}

// reportText is the core's report of a lookup, which is in Indonesian, in the
// app's language.
func reportText(report string) string {
	if lang() == i18n.ID {
		return report
	}
	return strings.NewReplacer(
		"Sesi pengunjung baru", tr("Sesi pengunjung baru", "New visitor session"),
		"Sesi pengunjung dipakai lagi", tr("Sesi pengunjung dipakai lagi", "Visitor session used again"),
		"Koneksi dipakai lagi", tr("Koneksi dipakai lagi", "Connection used again"),
		"Sesi · ", tr("Sesi", "Session")+" · ",
		"tanpa respons", tr("tanpa respons", "no answer"),
		"YouTube · tidak dikenal", "YouTube · "+tr("tidak dikenal", "not recognized"),
		"DNS gagal", "DNS "+tr("gagal", "failed"),
		// How a step of the fallback route ended (youtube.NoteStep).
		" · berhasil", " · "+tr("berhasil", "worked"),
		" · gagal", " · "+tr("gagal", "failed"),
		" · dibatalkan", " · "+tr("dibatalkan", "cancelled"),
		" · diminta verifikasi", " · "+tr("diminta verifikasi", "asked to verify"),
		" · ditolak", " · "+tr("ditolak", "refused"),
		" · diminta menunggu", " · "+tr("diminta menunggu", "asked to wait"),
		" · tidak tersambung", " · "+tr("tidak tersambung", "not connected"),
	).Replace(report)
}

func phoneTexts() phone.Texts {
	return phone.Texts{
		Hint: tr("Tempel tautan di sini", "Paste a link here"), Field: tr("Tautan video", "Video link"), Pause: tr("Jeda", "Pause"),
		Working: tr("Unduhan berjalan", "Downloads under way"), Done: tr("Unduhan selesai", "Finished downloads"),
	}
}

// dayName heads the downloads of t's day.
func dayName(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	day := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC) }
	switch int(day(now).Sub(day(t)).Hours() / 24) {
	case 0:
		return tr("Hari ini", "Today")
	case 1:
		return tr("Kemarin", "Yesterday")
	}
	return i18n.Day(lang(), t)
}

func clock(t time.Time) string { return i18n.TimeOfDay(lang(), t.Local()) }

func number(n int) string { return strconv.Itoa(n) }

// countText counts unfinished downloads.
func countText(n int) string {
	if n == 1 {
		return tr("1 unduhan aktif", "1 active download")
	}
	return trf("%d unduhan aktif", "%d active downloads", n)
}
