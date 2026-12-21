# Changelog

All notable changes to Keepin Desktop are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Pre-releases (`-beta.N`, `-rc.N`) are published on the Beta channel. The
notes the app shows for each version live in
[`internal/releasenotes/notes.json`](internal/releasenotes/notes.json); a test
keeps every version there listed here.

## [Unreleased]

### Added

- Stable and Beta update channels. Keepin reads a signed manifest for each
  channel from this repository and downloads releases from its GitHub
  Releases. Pre-release builds follow Beta until you choose otherwise in
  Settings.
- What's New, shown once after Keepin is updated.
- Update history in Settings: the versions this computer has run, and the
  notes of every release.
- Project documentation for contributors: development setup, architecture,
  licensing, security policy, and issue and pull request templates.

### Changed

- The project is developed in the open at
  [fraxzu/keepin](https://github.com/fraxzu/keepin), which is also where
  releases are published.

## [0.5.0-beta.1] - 2026-12-21

First public beta for Windows 10 and 11 (x64).

### Added

- Download from YouTube, TikTok, Instagram, Facebook and X, choosing from
  the qualities each video really offers: resolution, codec, frame rate and
  size.
- A queue for several links pasted at once, one per line, with progress,
  pause, resume, cancel and retry, up to four downloads at once. Downloads
  stopped by a pause, a lost connection or closing Keepin go on from the
  bytes already saved.
- YouTube video saved as progressive MP4 without re-encoding; audio as M4A
  or WebM/Opus, or MP3 with the optional FFmpeg.
- History of finished downloads by day, with search and a platform filter.
- Optional components installed only with consent: yt-dlp (required for
  downloads), FFmpeg and Deno, each verified against its publisher's
  checksum before it runs.
- Per-user installer and portable ZIP, local diagnostics, Indonesian and
  English, light and dark themes, keyboard shortcuts and screen reader
  labels.

### Known issues

- The packages are not Authenticode-signed, so Windows SmartScreen may warn.
- This build does not check for updates.
- See the release's `KNOWN-ISSUES.md` for the full list.

[Unreleased]: https://github.com/fraxzu/keepin/compare/v0.5.0-beta.1...HEAD
[0.5.0-beta.1]: https://github.com/fraxzu/keepin/releases/tag/v0.5.0-beta.1
