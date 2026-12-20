# Keepin Desktop

Lightweight native social media downloader for Windows, built with Go and
MyGo. No ads, no accounts, no telemetry.

Keepin Desktop is the Windows companion of [keepin.my.id](https://keepin.my.id/):
paste a link, see what will be saved, choose a quality, and get a file that
plays everywhere. Everything runs on your computer. No account, no ads, no
telemetry, no background service, and no dependency on Keepin's web backend.

> **Status: Phase 5 — distribution, release candidate (in review, not
> released).** `Keepin.exe` is the desktop app, drawn natively on the GPU
> with [MyGo](https://github.com/egoist/mygo) (`github.com/egoist/mygo/ui`,
> no WebView, no Electron). YouTube is read natively in Go; TikTok,
> Instagram, Facebook and X go through yt-dlp, which Keepin needs and sets
> up at the first start with your consent; MP3 goes through FFmpeg. See
> [`PRD.md`](PRD.md) (v1.4) for the plan, [`ARCHITECTURE.md`](ARCHITECTURE.md)
> for the layers, [`docs/PHASE5_REPORT.md`](docs/PHASE5_REPORT.md) for what
> Phase 5 delivers and measures, and [`docs/RELEASING.md`](docs/RELEASING.md)
> for the release steps.

## What the app does (Phases 2 to 5)

- Paste one link to see its thumbnail, title and duration, and the
  qualities that video really offers (MP4 · 2160p (4K), MP4 · 1080p, …,
  with dimensions, codec, frame rate and size), then download the one you
  choose. Paste several links, one per line, to queue them all: Auto takes
  each video's largest MP4, or a limit such as up to 1080p.
- A queue that is always in view, with progress, speed, time left, pause,
  cancel and retry; a Queue screen with filters and details. The queue is
  kept between runs: a download stopped by a pause, a lost connection or
  closing Keepin goes on from the bytes already saved when the source is
  still the same, and only once you choose to (Phase 4).
- History of finished downloads by day, with search, a platform filter and
  Open folder; it never touches your files, and can be turned off.
- Folder choice, queue quality, jobs at once (1–4), system, light or dark
  theme, and Indonesian or English, saved as you change them.
- [yt-dlp](https://github.com/yt-dlp/yt-dlp) is required for searching
  and downloading on every platform (PRD v1.4). The first start shows
  *Siapkan Keepin untuk mengunduh* with its publisher, version and size:
  **Pasang & Lanjutkan** downloads it, **Nanti** opens Keepin with search
  and downloads held (Settings, History, the queue and your files stay
  open). It reads TikTok, Instagram, Facebook and X, and is YouTube's
  fallback; YouTube itself stays native. At each start its files are
  checked against their recorded hashes without running it.
- MP3 is converted on your computer by FFmpeg, and Deno helps yt-dlp's
  YouTube fallback when it must; both are optional. No component ships with
  Keepin: each is downloaded only after you agree, from the version Keepin
  approves, with its size shown first and its official SHA-256 (and for
  yt-dlp its signature) checked before it runs. Settings installs, updates,
  repairs and removes them; removing yt-dlp holds search and downloads
  until it is installed again.
- Updates of Keepin itself (Phase 5): at most once a day while open, from a
  manifest signed with the owner's Ed25519 keys; a verified download is put
  in place when Keepin closes with no download unfinished, and a version
  that does not start is taken back automatically. A build without a
  release channel checks and installs nothing.
- A per-user installer (Inno Setup, no administrator rights) and a portable
  ZIP. Uninstalling keeps your data unless you ask, and then removes only
  the files Keepin manages: never your media, even inside its folders.
- Local diagnostics (codes, platforms, stages, versions; never links,
  titles or paths), viewable and exportable in Settings.
- Full keyboard use (`Ctrl+L` link, `Ctrl+J` queue, `Ctrl+,` settings,
  `Esc` stops a lookup), screen reader names and announcements, and
  layouts from 560 px wide at any display scale.

## What the engine does (Phase 1)

- Recognizes YouTube links (watch, `youtu.be`, Shorts, mobile, music,
  embed) inside share text, and rejects look-alike domains, credentials,
  odd ports and private addresses.
- Reads the title, duration, thumbnail and qualities natively in Go, through
  YouTube's player API as the visionOS client, signed out. No yt-dlp, FFmpeg
  or Deno is needed or run.
- Downloads video and audio in ranged chunks with progress, retries,
  expired-URL refresh and cancellation, without holding media in memory.
- Joins H.264 (or AV1) video and AAC audio into a **progressive MP4 with
  faststart** (`ftyp → moov → mdat`, no fragments) with [mp4ff](https://github.com/Eyevinn/mp4ff),
  without re-encoding, keeping each track's timescale and real durations in
  `mvhd`, `tkhd` and `mdhd`, so players and galleries show the right length.
- Saves M4A (AAC) and WebM (Opus) audio.
- Verifies every result before naming it; a failed or canceled job leaves no
  file behind and is never reported as a success.

Only download media you are allowed to save, and follow each platform's
terms, including [YouTube's](https://www.youtube.com/static?template=terms).

## Build

Requires Go 1.27 or later on Windows x64. CI (GitHub Actions) runs the
same checks on every push and pull request: gofmt, `go mod verify`,
`go vet`, `go test`, a Windows build and an Android ARM64 compile check of
the shared core.

```powershell
powershell -File scripts\build.ps1        # release builds: dist\Keepin.exe, keepin-engine.exe, keepin-release.exe
ISCC.exe /DAppVersion=0.5.0 /DFileVersion=0.5.0.0 installer\keepin.iss   # per-user installer (Inno Setup 6.3+)
$env:KEEPIN_TRACE=1                       # optional: print each range's HTTP status (never URLs)
go test ./...                             # unit and integration tests (offline)
go test -short ./...                      # skips the 600 MB memory test
```

Or directly: `go build -trimpath -ldflags "-s -w -H windowsgui" -o dist\Keepin.exe .\cmd\keepin`
(and without `-H windowsgui` for `.\cmd\keepin-engine`). Set
`KEEPIN_DATA_DIR` to run the app on a separate settings folder, as tests
and benchmarks do.

## Use the test tool

```powershell
dist\keepin-engine.exe info "https://youtu.be/aqz-KE-bpKQ" --thumb preview.jpg
dist\keepin-engine.exe download "https://youtu.be/aqz-KE-bpKQ" --quality 1080
dist\keepin-engine.exe download "https://www.youtube.com/shorts/<id>" --quality m4a --out D:\Media
dist\keepin-engine.exe check "D:\Media\file.mp4" --video --audio --duration 634.6
dist\keepin-engine.exe idle --seconds 90      # for memory and CPU measurements
```

Qualities: `best`, `1080`, `720`, `480`, `m4a`, `opus`, or an exact option ID
from `info` with `--option`. Files go to `Downloads\Keepin` by default. Press
`Ctrl+C` to cancel; the job's temporary folder is removed.

## Layout

The shared core is pure Go and builds for Windows and Android alike; OS
code lives in adapters. See [ARCHITECTURE.md](ARCHITECTURE.md).

```
cmd/keepin/               Keepin.exe, the Windows app (a host)
cmd/keepin-engine/        Phase 1 command-line test tool (a host)
internal/ui/              MyGo screens, theme, Figtree font, icons (UI)
internal/jobs/            the download queue (core)
internal/settings/        versioned settings file, atomic writes (core)
internal/i18n/            Indonesian and English strings and numbers (core)
internal/engine/          one job, from link to verified file (core)
internal/platform/        shared media shape; youtube/ is the native client (core)
internal/planner/         quality classes and option choice (core)
internal/transfer/        ranged HTTP download with checks and retries (core)
internal/media/mp4mux/    fragmented/progressive inputs → progressive MP4 (core)
internal/media/mp4check/  MP4 contract check, PRD 6.3 (core)
internal/media/webm/      WebM/Opus check (core)
internal/media/mp4test/   synthetic MP4 fixtures for tests (core)
internal/link/            link recognition, validation, bulk paste lines (core)
internal/fsutil/          safe names, no-overwrite claims (core)
internal/apperr/          stable error codes and messages, PRD 11 (core)
internal/components/      approved yt-dlp, FFmpeg and Deno: consent, install, checks (core)
internal/tool/            how the core runs a component, through the host (core)
internal/platform/ytdlp/  TikTok, Instagram, Facebook, X and YouTube's fallback (core)
internal/media/mp4probe/  reads a remote MP4's tracks before download (core)
internal/media/mp3check/  MP3 result check (core)
internal/hostfs/          desktop storage, data folder, Explorer (OS adapter)
internal/hostexec/        runs a component in its own Job Object (OS adapter)
internal/update/          signed update manifest and the daily check (core)
internal/diag/            local diagnostics with nothing personal (core)
internal/history/         finished downloads, history.json (core)
internal/selfupdate/      puts an update in place on close, takes it back (host)
internal/owned/           ledger of the files Keepin made, the only ones it removes (core)
internal/dataclean/       the uninstaller's removal of Keepin's own files (host)
cmd/keepin-release/       the owner's offline release tool: keys, signing (host)
installer/                Inno Setup script of the per-user installer
internal/integration/     tests against the real publishers and platforms
internal/archtest/        keeps OS and UI code out of the core
```

## License

Keepin Desktop is dual-licensed under the [MIT License](LICENSE-MIT) **or**
the [GNU General Public License v3.0 only](LICENSE-GPL), at your option
(`SPDX-License-Identifier: MIT OR GPL-3.0-only`). Contributions are accepted
under both. Third-party components are listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
