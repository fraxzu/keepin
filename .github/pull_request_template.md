## What and why

<!-- What does this change, and why? Link the issue it addresses: "Fixes #123". -->

## How it was tested

<!-- Tests added or changed, and anything checked by hand. -->

## Checklist

- [ ] `gofmt -l .` prints nothing and `go vet ./...` is clean.
- [ ] `go test ./...` passes, with a test for each fix or feature.
- [ ] The shared core still passes `internal/archtest` and the Android ARM64 check.
- [ ] User-visible strings exist in Indonesian and English.
- [ ] UI changes include light and dark screenshots, and work with the keyboard and a screen reader.
- [ ] `CHANGELOG.md` is updated under *Unreleased* for user-visible changes.
- [ ] New dependencies are compatible with `MIT OR GPL-3.0-only` and listed in `THIRD_PARTY_NOTICES.md`.
- [ ] Nothing secret or personal is added: no credentials, cookies, keys, signed URLs, personal data or media.
- [ ] Commits follow Conventional Commits, one responsibility each.
