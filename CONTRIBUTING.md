# Contributing to Keepin

Thank you for helping. Keepin is a small, local-first app for Windows and Android.
Each change is judged by whether it keeps Keepin fast, private and correct.

## Before you start

- **Bugs.** Search the [issues](https://github.com/fraxzu/keepin/issues)
  first, then open one with the *Bug report* form.
- **Ideas.** Open a *Feature request* and describe the problem before you
  write code. Larger changes are easier to accept once the approach is
  agreed.
- **Security problems** are never reported in public issues. Follow
  [SECURITY.md](SECURITY.md).

[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) explains how to set up, build
and test Keepin. [ARCHITECTURE.md](ARCHITECTURE.md) explains how the code
is organized.

## Ground rules

- **Privacy.** Keepin has no telemetry, analytics, accounts, ads or
  background services, and contributions keep it that way.
- **Nothing secret in the repository.** Never commit any of these:
  - credentials, cookies, API keys or signing keys;
  - server configuration or personal data;
  - downloaded media.

  Signed media URLs, tokens and cookies must not reach logs or error
  messages.
- **YouTube stays native.** The YouTube route stays native Go. yt-dlp,
  FFmpeg and Deno are optional components installed only with the user's
  permission. FFmpeg is used for MP3 only, never to repair or join video.
- **Verified results.** MP4 results must pass `internal/media/mp4check`:
  progressive, faststart, real durations. A failed job must never leave a
  file that looks finished.
- **Only Keepin's own files.** Keepin removes only the files it can prove it
  made (`internal/owned`). Code that deletes, trims or overwrites a file
  goes through that ledger.
- **Respect platform restrictions.** Keepin does not try other routes
  around a platform's restrictions, sign-ins or refusals. The one exception
  is YouTube's bot check, which may go to the yt-dlp fallback, without an
  account or cookies.
- **Product decisions.** They are recorded in [PRD.md](PRD.md), written in
  Indonesian. Propose a change of direction in an issue first.

## Making a change

1. Fork the repository and create a branch from `main`: `feat/<topic>`,
   `fix/<topic>` or `docs/<topic>`.
2. Keep the code formatted and checked: `gofmt -l .` must print nothing,
   and `go vet ./...` must be clean.
3. `go test ./...` must pass. Add a test for each fix and feature. Tests
   run offline: use `httptest` and the fixtures in `internal/media/mp4test`,
   not the network.
4. For the shared core, keep `internal/archtest` passing and the Android
   ARM64 check compiling (see [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)).
   MyGo and OS APIs belong to the UI and host layers only.
5. For UI changes:
   - Follow Keepin's look: pill controls, hairline borders, light and dark,
     with Figtree and warm monochrome by default. Settings offers other colors
     and fonts, so check that the change works with them too.
   - Keep every control reachable by keyboard, with a name a screen reader
     reads out.
   - Add or update the strings in Indonesian and English
     (`internal/i18n/catalog.go`).
   - Attach light and dark screenshots to the pull request. `ui.Tester` can
     render them without capturing your screen.
6. Update [CHANGELOG.md](CHANGELOG.md) under *Unreleased* for user-visible
   changes.

## Commits and pull requests

- Commits follow [Conventional Commits](https://www.conventionalcommits.org/)
  in English, such as `feat(engine): …`, `fix(transfer): …`, `test(core): …`,
  `docs: …` or `ci: …`. The body explains why the change is made.
- Keep each commit to one responsibility, so it can be reviewed and
  reverted on its own.
- Open a pull request against `main` and fill in its template. CI must
  pass:
  - `gofmt`, `go vet` and `go test`;
  - a Windows build;
  - the race detector;
  - the Android ARM64 check of the shared core.
- Changes land in `main` through reviewed pull requests, and nothing is
  force-pushed.
- Parts of Keepin are written with AI assistance. Such commits carry a
  `Co-authored-by:` trailer naming the assistant, such as
  `Co-authored-by: Claude Opus 5.5 <noreply@anthropic.com>`. Credit
  whoever helped with your change in the same way.

## Translations of the README

`README.md` is the source. The other languages (`README.id.md` and so on) are
short on purpose: they leave versions, sizes and checksums to the English page
and the releases, so that they do not go out of date. Corrections and new
languages are welcome; add a new one to the row at the top of every README.

## License of contributions

Keepin is licensed under `MIT OR GPL-3.0-only`. By submitting a
contribution you agree that it is licensed under **both** licenses, and
you confirm you have the right to do so, for example with a
`Signed-off-by:` line as in the
[Developer Certificate of Origin](https://developercertificate.org/).

New dependencies must be compatible with both licenses; MIT, BSD,
Apache-2.0 and similar permissive licenses are. Add each one to
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) in the same change, and
see [docs/LICENSING.md](docs/LICENSING.md).

## Reporting problems

Include:
- the Keepin version, from *Settings → About*;
- the Windows version;
- the error code shown, such as `source_refused`;
- the steps you took.

Diagnostics from *Settings → Privacy* contain no links, titles or paths;
review them before you attach them. Never attach cookies, signed URLs or
private media.
