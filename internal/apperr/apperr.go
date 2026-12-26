// Package apperr defines the stable error codes of Keepin Desktop (PRD
// section 11). Codes are used by tests and diagnostics; users see the short
// sentence in their language.
package apperr

import (
	"context"
	"errors"
	"fmt"
)

// Code is a stable, machine-readable error code.
type Code string

// Refusal identifies the kind of access denial without recording server
// responses. The numbers are part of queue.json. Zero is unspecified.
type Refusal uint8

const (
	VerifyHuman  Refusal = 1
	Unauthorized Refusal = 2
	Forbidden    Refusal = 3
)

const (
	InvalidLink Code = "invalid_link"
	Unsupported Code = "unsupported"
	Restricted  Code = "restricted"
	// SourceRefused: the platform's server explicitly refused to serve
	// the media or the request to this client (such as a 403 on its media
	// or a bot verification). Keepin stops; only YouTube's bot check and
	// a refusal of its media server are first taken to the yt-dlp
	// fallback, once, by the engine.
	SourceRefused Code = "source_refused"
	Unavailable   Code = "unavailable"
	// NotGiven: the post exists, or may, but its platform gives a signed-out
	// visitor no file of it.
	NotGiven    Code = "not_given"
	RateLimited Code = "rate_limited"
	NoFormat    Code = "no_format"
	// NoVideo: the post holds pictures only, such as a slideshow.
	NoVideo Code = "no_video"
	// ServiceDown: the server that finds the media does not work now.
	ServiceDown      Code = "service_down"
	ToolRequired     Code = "tool_required"
	ToolIntegrity    Code = "tool_integrity"
	Offline          Code = "offline"
	RestartNeeded    Code = "restart_needed"
	DiskFull         Code = "disk_full"
	FolderDenied     Code = "folder_denied"
	MediaInvalid     Code = "media_invalid"
	StateWriteFailed Code = "state_write_failed"
	UpdateFailed     Code = "update_failed"
	// Canceled is not shown as a failure: the user stopped the job.
	Canceled Code = "canceled"
	// Internal marks an unexpected failure; the stage and code are shown.
	Internal Code = "internal"
)

// messages holds the short user-facing sentences, Indonesian and English.
var messages = map[Code][2]string{
	InvalidLink:   {"Tautan belum lengkap atau tidak valid.", "The link is incomplete or invalid."},
	Unsupported:   {"Platform ini belum didukung.", "This platform is not supported yet."},
	Restricted:    {"Video ini memerlukan izin akses.", "This video requires access permission."},
	SourceRefused: {"Sumber menolak mengirim media ini ke Keepin. Berkas belum disimpan.", "The source refused to send this media to Keepin. The file was not saved."},
	Unavailable:   {"Video tidak tersedia atau sudah dihapus.", "The video is unavailable or was removed."},
	NotGiven: {"Platform tidak memberikan video ini ke Keepin. Video yang sudah dihapus, drama pendek, postingan privat, dan yang dibatasi wilayahnya tidak bisa disimpan.",
		"The platform does not give this video to Keepin. Removed videos, short dramas, private posts and region-limited ones cannot be saved."},
	RateLimited:      {"Platform meminta kita menunggu.", "The platform asks us to wait."},
	NoFormat:         {"Kualitas yang dipilih tidak tersedia.", "The selected quality is not available."},
	NoVideo:          {"Postingan ini tidak berisi video.", "This post holds no video."},
	ServiceDown:      {"Layanan sedang gangguan. Coba lagi nanti.", "The service is down. Try again later."},
	ToolRequired:     {"Unduhan ini memerlukan komponen tambahan.", "This download needs an additional component."},
	ToolIntegrity:    {"Berkas komponen gagal diverifikasi dan tidak dipasang.", "The component failed verification and was not installed."},
	Offline:          {"Koneksi terputus.", "The connection was lost."},
	RestartNeeded:    {"Sumber berubah. Unduhan perlu dimulai dari awal.", "The source changed. The download must start over."},
	DiskFull:         {"Ruang kosong tidak cukup untuk menyimpan hasil.", "Not enough free space to save the result."},
	FolderDenied:     {"Keepin tidak bisa menulis ke folder ini.", "Keepin cannot write to this folder."},
	MediaInvalid:     {"Durasi atau trek hasil belum sesuai. Berkas belum disimpan.", "The result's duration or tracks are not right. The file was not saved."},
	StateWriteFailed: {"Perubahan belum tersimpan.", "The change was not saved."},
	UpdateFailed:     {"Pembaruan gagal. Versi sebelumnya tetap aktif.", "The update failed. The previous version stays active."},
	Canceled:         {"Dibatalkan.", "Canceled."},
	Internal:         {"Terjadi kesalahan tak terduga.", "An unexpected error occurred."},
}

// Message returns the user-facing sentence for code in lang ("id" or "en").
// i18n.Error has it in every language of the interface.
func Message(code Code, lang string) string {
	m, ok := messages[code]
	if !ok {
		m = messages[Internal]
	}
	if lang == "en" {
		return m[1]
	}
	return m[0]
}

// Codes returns every error code that has a sentence.
func Codes() []Code {
	out := make([]Code, 0, len(messages))
	for c := range messages {
		out = append(out, c)
	}
	return out
}

// Error is an error with a stable code. Detail is a diagnostic description
// that must never contain signed media URLs, tokens or cookies.
type Error struct {
	Code    Code
	Detail  string
	Refusal Refusal
	// RetryAfter is the wait the platform asked for, in seconds, when known.
	RetryAfter int
	// Fallback tells that the yt-dlp fallback route (Phase 3) may handle
	// this failure: set only for a technical incompatibility of the native
	// route (an answer it cannot read, streams it cannot use), never for a
	// refusal, a sign-in or a verification (PRD 6.1).
	Fallback bool
	// Tool names the component a tool_required failure waits for:
	// "yt-dlp", "ffmpeg" or "deno".
	Tool string
	Err  error
}

func (e *Error) Error() string {
	s := string(e.Code)
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// New returns an *Error with code and a formatted detail.
func New(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...)}
}

// Wrap returns an *Error with code wrapping err.
func Wrap(code Code, err error, format string, args ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, args...), Err: err}
}

// CodeOf returns the code of err: the first *Error in its chain, Canceled
// for a context cancellation, Internal otherwise, and "" for nil.
func CodeOf(err error) Code {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if errors.Is(err, context.Canceled) {
		return Canceled
	}
	return Internal
}

// Is reports whether err carries code.
func Is(err error, code Code) bool { return CodeOf(err) == code }

func RefusalOf(err error) Refusal {
	var e *Error
	if errors.As(err, &e) && e.Code == SourceRefused {
		return e.Refusal
	}
	return 0
}

// WithFallback marks e as a failure the yt-dlp fallback could handle.
func (e *Error) WithFallback() *Error {
	e.Fallback = true
	return e
}

// NeedTool returns a tool_required failure waiting for the component tool.
func NeedTool(tool, format string, args ...any) *Error {
	return &Error{Code: ToolRequired, Tool: tool, Detail: fmt.Sprintf(format, args...)}
}

// ToolOf returns the component a tool_required failure waits for, or "".
func ToolOf(err error) string {
	var e *Error
	if errors.As(err, &e) && e.Code == ToolRequired {
		return e.Tool
	}
	return ""
}

// Known reports whether c is one of Keepin's error codes.
func Known(c Code) bool {
	_, ok := messages[c]
	return ok || c == Canceled || c == Internal
}
