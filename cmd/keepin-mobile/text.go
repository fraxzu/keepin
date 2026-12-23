package main

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"keepin.my.id/desktop/cmd/keepin-mobile/phone"
	"keepin.my.id/desktop/internal/i18n"
)

// english is the interface's language: the queue's goroutines word the
// notification while the window shows the same.
var english atomic.Bool

func lang() i18n.Lang {
	if english.Load() {
		return i18n.EN
	}
	return i18n.ID
}

// tr picks the text of the language shown.
func tr(id, en string) string {
	if english.Load() {
		return en
	}
	return id
}

// size words n bytes, a phone's free space in gigabytes.
func size(n int64) string {
	if n < 1e9 {
		return i18n.Size(lang(), n)
	}
	text := strconv.FormatFloat(float64(n)/1e9, 'f', 1, 64) + " GB"
	if !english.Load() {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text
}

var connectionWords = strings.NewReplacer("Sesi pengunjung baru", "New visitor session", "Sesi pengunjung dipakai lagi", "Visitor session used again",
	"Koneksi dipakai lagi", "Connection used again", "Sesi · ", "Session · ", "tanpa respons", "no answer",
	// How a step of the fallback route ended (youtube.NoteStep).
	" · berhasil", " · worked", " · gagal", " · failed", " · dibatalkan", " · cancelled", " · diminta verifikasi", " · asked to verify",
	" · ditolak", " · refused", " · diminta menunggu", " · asked to wait", " · tidak tersambung", " · not connected")

// reportText is the core's report of a lookup in the app's language.
func reportText(report string) string {
	if !english.Load() {
		return report
	}
	return connectionWords.Replace(report)
}

func phoneTexts() phone.Texts {
	return phone.Texts{
		Hint: tr("Tempel tautan di sini", "Paste a link here"), Field: tr("Tautan video", "Video link"), Pause: tr("Jeda", "Pause"),
		Working: tr("Unduhan berjalan", "Downloads under way"), Done: tr("Unduhan selesai", "Finished downloads"),
	}
}

var months = [...]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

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
	month := t.Month().String()
	if !english.Load() {
		month = months[t.Month()-1]
	}
	return strconv.Itoa(t.Day()) + " " + month + " " + strconv.Itoa(t.Year())
}

func clock(t time.Time) string { return t.Local().Format(tr("15.04", "15:04")) }

func number(n int) string { return strconv.Itoa(n) }

// countText counts unfinished downloads.
func countText(n int) string {
	if n == 1 {
		return tr("1 unduhan aktif", "1 active download")
	}
	return number(n) + tr(" unduhan aktif", " active downloads")
}
