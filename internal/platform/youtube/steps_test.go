package youtube

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"keepin.my.id/desktop/internal/apperr"
)

func TestNoteStepOutcomes(t *testing.T) {
	coded := func(code apperr.Code, r apperr.Refusal) error {
		return &apperr.Error{Code: code, Refusal: r, Detail: "secret " + id, Err: errors.New("https://example.invalid/secret")}
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		name string
		ctx  context.Context
		err  error
		want string
	}{
		{"done", context.Background(), nil, "berhasil"},
		{"canceled", canceled, context.Canceled, "dibatalkan"},
		{"canceled while refused", canceled, coded(apperr.SourceRefused, apperr.VerifyHuman), "dibatalkan"},
		{"bot check", context.Background(), coded(apperr.SourceRefused, apperr.VerifyHuman), "diminta verifikasi"},
		{"wrapped bot check", context.Background(), fmt.Errorf("secret: %w", coded(apperr.SourceRefused, apperr.VerifyHuman)), "diminta verifikasi"},
		{"401", context.Background(), coded(apperr.SourceRefused, apperr.Unauthorized), "ditolak"},
		{"403", context.Background(), coded(apperr.SourceRefused, apperr.Forbidden), "ditolak"},
		{"refused", context.Background(), coded(apperr.SourceRefused, 0), "ditolak"},
		{"429", context.Background(), coded(apperr.RateLimited, 0), "diminta menunggu"},
		{"offline", context.Background(), coded(apperr.Offline, 0), "tidak tersambung"},
		{"needs a tool", context.Background(), apperr.NeedTool("deno", "secret"), "gagal"},
		{"unknown", context.Background(), errors.New("secret " + id), "gagal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, d := WithDiagnostics(c.ctx)
			NoteStep(ctx, StepBotGuard, c.err)
			if got, want := strings.Join(d.steps, "\n"), "BotGuard · "+c.want; got != want {
				t.Errorf("step = %q, want %q", got, want)
			}
		})
	}
}

// The steps close the report of the lookup they belong to, in order.
func TestNoteStepOrder(t *testing.T) {
	c, _, _ := server(t, answer("LOGIN_REQUIRED", "not a bot", "secret-visitor"))
	ctx, d := WithDiagnostics(context.Background())
	if _, err := c.Fetch(ctx, id); err == nil {
		t.Fatal("the bot check was accepted")
	}
	_, other := WithDiagnostics(context.Background())
	NoteStep(ctx, StepBotGuard, nil)
	NoteStep(ctx, StepYtDlp, apperr.New(apperr.SourceRefused, "x"))
	NoteStep(ctx, StepYtDlpV4, apperr.New(apperr.Offline, "x"))
	NoteStep(ctx, StepYtDlpV6, nil)
	want := "\nYouTube · LOGIN_REQUIRED\nBotGuard · berhasil\nyt-dlp · ditolak\nyt-dlp IPv4 · tidak tersambung\nyt-dlp IPv6 · berhasil"
	if got := d.String(); !strings.HasSuffix(got, want) {
		t.Errorf("report = %q", got)
	}
	if len(other.steps) != 0 {
		t.Errorf("another lookup's steps = %q", other.steps)
	}
}

func TestNoteStepWithoutObserver(t *testing.T) {
	ctx := context.Background()
	NoteStep(ctx, StepYtDlp, nil)
	NoteStep(ctx, StepYtDlp, errors.New("x"))
	if diagnostics(ctx) != nil {
		t.Error("an observer appeared")
	}
}
