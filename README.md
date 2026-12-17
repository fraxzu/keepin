# Keepin Desktop

Lightweight native social media downloader for Windows, built with Go and
MyGo. No ads, no accounts, no telemetry.

Keepin Desktop is the Windows companion of [keepin.my.id](https://keepin.my.id/):
paste a link, see what will be saved, choose a quality, and get a file that
plays everywhere. Everything runs on your computer. No account, no ads, no
telemetry, no background service, and no dependency on Keepin's web backend.

> **Status: Phase 1 — engine only.** This stage proves the native YouTube
> engine and MP4 muxing through a command-line test tool. The desktop UI,
> drawn natively on the GPU with [MyGo](https://github.com/egoist/mygo)
> (`github.com/egoist/mygo/ui`, no WebView, no Electron), arrives in
> Phase 2. See [`PRD.md`](PRD.md) (v1.2) for the full plan and
> [`ARCHITECTURE.md`](ARCHITECTURE.md) for how the code is layered.

## What Phase 1 does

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
powershell -File scripts\build.ps1        # release build to dist\keepin-engine.exe
$env:KEEPIN_TRACE=1                       # optional: print each range's HTTP status (never URLs)
go test ./...                             # unit and integration tests (offline)
go test -short ./...                      # skips the 600 MB memory test
```

Or directly: `go build -trimpath -ldflags "-s -w" -o dist\keepin-engine.exe .\cmd\keepin-engine`.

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
cmd/keepin-engine/        Phase 1 command-line test tool (a host)
internal/engine/          one job, from link to verified file (core)
internal/platform/        shared media shape; youtube/ is the native client (core)
internal/planner/         quality classes and option choice (core)
internal/transfer/        ranged HTTP download with checks and retries (core)
internal/media/mp4mux/    fragmented/progressive inputs → progressive MP4 (core)
internal/media/mp4check/  MP4 contract check, PRD 6.3 (core)
internal/media/webm/      WebM/Opus check (core)
internal/media/mp4test/   synthetic MP4 fixtures for tests (core)
internal/link/            link recognition and validation (core)
internal/fsutil/          safe names, no-overwrite claims (core)
internal/apperr/          stable error codes and messages, PRD 11 (core)
internal/hostfs/          desktop storage: Downloads, free space, MoveFileEx (OS adapter)
internal/archtest/        keeps OS and UI code out of the core
```

## License

Keepin Desktop is dual-licensed under the [MIT License](LICENSE-MIT) **or**
the [GNU General Public License v3.0 only](LICENSE-GPL), at your option
(`SPDX-License-Identifier: MIT OR GPL-3.0-only`). Contributions are accepted
under both. Third-party components are listed in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
