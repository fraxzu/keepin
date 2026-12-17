# Contributing to Keepin Desktop

Thank you for helping. Keepin Desktop is a small, local-first Windows app;
changes are judged by whether they keep it fast, private and correct.

## License of contributions

Keepin Desktop is licensed under `MIT OR GPL-3.0-only`. By submitting a
contribution you agree that it is licensed under **both** licenses, and you
confirm you have the right to do so (for example, by adding a
`Signed-off-by:` line, as in the [Developer Certificate of Origin](https://developercertificate.org/)).

New dependencies must be compatible with both licenses (MIT, BSD, Apache-2.0
and similar permissive licenses are). Add each one to
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) in the same change.

## Ground rules

- The product requirements live in [PRD.md](PRD.md). Follow it; propose
  changes to the decisions K01–K08 in an issue first.
- No telemetry, analytics, accounts, ads or background services.
- Never commit credentials, cookies, API keys, signing keys, server
  configuration, personal data or downloaded media. Signed media URLs,
  tokens and cookies must not reach logs or error messages.
- The YouTube route stays native Go. yt-dlp, FFmpeg and Deno are optional
  components installed only with the user's permission; FFmpeg is used for
  MP3 only, never to repair or join video.
- MP4 results must pass `internal/media/mp4check` (progressive, faststart,
  real durations). A failed job must never leave a file that looks finished.

## Workflow

1. `gofmt -w .` and `go vet ./...` must be clean.
2. `go test ./...` must pass. Add a test for each fix; tests run offline
   (use `httptest` and `internal/media/mp4test` fixtures, not the network).
3. Keep commits focused, with a message that explains why.
4. For UI work (Phase 2+), follow PRD section 5.9: Astryx patterns,
   implemented natively with MyGo's native UI (`github.com/egoist/mygo/ui`),
   with Keepin's identity (Figtree, warm monochrome, pill controls,
   hairline borders, pastel status badges, light and dark). Include light
   and dark screenshots and the keyboard and Narrator checks.
5. MyGo belongs to the UI and host layers only. The shared core must stay
   free of UI frameworks and OS APIs (`internal/archtest` enforces it) and
   keep compiling for Android ARM64.

## Branches, commits and reviews

- `main` holds the verified baseline. Nothing is merged into it before the
  independent review and the owner's approval; no force pushes.
- Work happens on branches: `feature/phase-2-mygo-ui`,
  `feature/phase-3-platforms`, `feature/phase-4-queue`,
  `feature/phase-5-release`, and `fix/<short-name>` for fixes, each
  opened as a pull request for review.
- Commits follow [Conventional Commits](https://www.conventionalcommits.org/)
  in English, such as `feat(engine): …`, `fix(transfer): …`,
  `test(core): …`, `docs: …`, `ci: …`.
- Work done with Claude carries the trailer
  `Co-authored-by: Claude Opus 5.5 <noreply@anthropic.com>`.

## Reporting problems

Include the Keepin version, Windows version, the error code shown (such as
`media_invalid`), and the steps. Do not attach cookies, signed URLs or
private media.
