# Developing Keepin

This guide covers setting up a development machine, building, testing and
the tools around Keepin. Read [ARCHITECTURE.md](../ARCHITECTURE.md) for how
the code is organized and [CONTRIBUTING.md](../CONTRIBUTING.md) for how
changes are made.

## Requirements

- Windows 10 or 11, x64.
- [Go 1.27.5](https://go.dev/dl/) or later. `go.mod` names the exact version.
- Git.

No C compiler is needed: Keepin builds with `CGO_ENABLED=0`, and MyGo
reaches the system through [purego](https://github.com/ebitengine/purego).

Optional tools:
- **A C compiler** (MinGW-w64 `gcc`), only for the race detector.
- **[Inno Setup](https://jrsoftware.org/isinfo.php) 6.3 or later,** only to
  build the installer. It is tested with 6.7.4, and a per-user install is
  enough.

## Build and run

```powershell
git clone https://github.com/fraxzu/keepin.git
cd keepin
go build -o dist\Keepin.exe .\cmd\keepin   # a development build
.\dist\Keepin.exe
```

Release builds go through the script, which prints each file's size and
SHA-256 together with the commit they came from:

```powershell
powershell -File scripts\build.ps1 -Version 0.5.0-dev
```

It writes three programs to `dist\`:
- `Keepin.exe`, the app;
- `keepin-engine.exe`, the command-line test tool;
- `keepin-release.exe`, the release tool, which never ships.

A build without `-UpdateKeys` never checks for updates; see
[RELEASING.md](RELEASING.md).

### A separate profile

`KEEPIN_DATA_DIR` points Keepin at another data folder. Tests, benchmarks
and screenshots use it so that they never touch your own settings, queue or
history:

```powershell
$env:KEEPIN_DATA_DIR = "$env:TEMP\keepin-dev"
.\dist\Keepin.exe
```

## Test

```powershell
gofmt -l .               # must print nothing
go vet ./...
go test ./...            # offline: httptest servers and generated media
go test -short ./...     # skips the 600 MB memory test
```

Default tests use synthetic data and local HTTP servers. Leave the integration environment variable unset for offline testing.
- **`internal/integration`** tests against the real platforms and
  publishers. They run only when `KEEPIN_INTEGRATION_DIR` names a folder.
- **The race detector** needs cgo, and so a C compiler:

  ```powershell
  $env:CGO_ENABLED = "1"; go test -race ./...
  ```

- **The Android ARM64 check.** The shared core must keep building for
  Android (Phase 6). The UI layer is left out:

  ```powershell
  $env:GOOS = "android"; $env:GOARCH = "arm64"; $env:CGO_ENABLED = "0"
  $core = go list ./internal/... | Where-Object { $_ -notmatch '/internal/(ui|archtest)$' }
  go build $core; go vet $core
  ```

- **`internal/archtest`** fails if a core package imports MyGo, an OS API
  or `os/exec`.

CI (GitHub Actions, [.github/workflows/ci.yml](../.github/workflows/ci.yml))
runs all of these on every push and pull request.

### Screenshots

`ui.Tester` renders the real view offscreen with sample data. No screen is
captured and nobody's media is shown. The README's images come from
`TestReadmeShots`:

```powershell
$env:KEEPIN_SHOTS = "$env:TEMP\keepin-shots"; New-Item -ItemType Directory -Force $env:KEEPIN_SHOTS
go test -run TestReadmeShots ./internal/ui
```

## The engine test tool

`keepin-engine.exe` runs the download engine without the window. It is
useful to reproduce a problem with a single link:

```powershell
dist\keepin-engine.exe info "https://youtu.be/aqz-KE-bpKQ" --thumb preview.jpg
dist\keepin-engine.exe download "https://youtu.be/aqz-KE-bpKQ" --quality 1080
dist\keepin-engine.exe download "https://www.youtube.com/shorts/<id>" --quality m4a --out D:\Media
dist\keepin-engine.exe check "D:\Media\file.mp4" --video --audio --duration 634.6
dist\keepin-engine.exe idle --seconds 90      # for memory and CPU measurements
```

- **Qualities:** `best`, `1080`, `720`, `480`, `m4a`, `opus`, or an exact
  option ID from `info` with `--option`.
- **Output:** files go to `Downloads\Keepin` by default.
- **Cancel:** `Ctrl+C` cancels, and the job's temporary folder is removed.
- **Tracing:** `KEEPIN_TRACE=1` prints each range's HTTP status, never the
  URL.

## What the engine does

YouTube links are recognized:
- inside share text, for watch, `youtu.be`, Shorts, mobile, music and embed
  links;
- look-alike domains, credentials, odd ports and private addresses are
  rejected.

The title, duration, thumbnail and qualities are read natively in Go,
through YouTube's player API as the visionOS client, signed out.

Downloads are made in ranged chunks:
- with progress, retries, refresh of expired URLs and cancellation;
- without holding media in memory.

H.264, AV1 or H.265 video and AAC audio are joined into a **progressive MP4 with
faststart** (`ftyp → moov → mdat`, no fragments):
- with [mp4ff](https://github.com/Eyevinn/mp4ff), without re-encoding;
- keeping each track's timescale and real durations in `mvhd`, `tkhd` and
  `mdhd`.

Every result is verified before it is named. A failed or canceled job
leaves no file behind.

TikTok, Instagram, Facebook and X, and YouTube's fallback, go through
yt-dlp (`internal/platform/ytdlp`). MP3 is converted by FFmpeg.

## Android app (preview)

`cmd/keepin-mobile` is built by the MyGo CLI at the version `go.mod` names.
It needs JDK 17, Android SDK platform 36 and an NDK (28.2.13676358 is what
the preview is built with, installed under the SDK's `ndk` folder).

```powershell
go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13
mygo doctor
mygo build -platform android/arm64   # phones: dist\android\keepin-<version>.apk
mygo build -platform android/amd64   # x86_64 emulators, same file name
```

Without `android.keystore` in `mygo.json` the APK is signed with this
machine's debug key: for tests only. Keep a release key outside the
repository.

An ARM64 APK does not start on an x86_64 emulator. Its translator lacks an
instruction Go reads the processor's features with, and does not always
pass on the variables that name the app's folders. ARM phones have neither
problem. Use the `android/amd64` build on the emulator.

To test the queue on a device without asking YouTube, build a copy of the
tree outside the repository with another `identifier` in `mygo.json` and, in
`cmd/keepin-mobile/main.go`, `YouTube.BaseURL` and `MediaHostAllowed` set to a
server on this computer. `adb reverse tcp:18080 tcp:18080` lets the device
reach it, and the app you use every day keeps its data. `uiautomator dump`
fails while progress is moving, so read progress from
`dumpsys notification --noredact` or a screenshot.

`Engine.Readers` names what reads each platform besides YouTube: those of
`internal/engine/readers.go` on every host, and on Android more.
`internal/platform/tikwm` sends the TikTok link to tikwm.com, the service
Keepin Web uses, and `internal/platform/facebook` reads the post's public
page. Instagram and X go through yt-dlp. Android runs only programs that
came with the app, so the APK carries Python, yt-dlp, yt-dlp-ejs 0.9.0,
QuickJS-NG v0.18.0 and certifi, and LAME for MP3, which are not in this
repository. Fetch them before building; each is of a fixed version and
checked against its SHA-256, and QuickJS-NG (as `libqjs.so`) and LAME are
compiled from their source with the NDK:

```powershell
go run ./cmd/keepin-mobile/fetch
```

A build without them leaves out MP3, Instagram and X, and the YouTube
fallback. An x86_64 emulator has MP3 but no Python, which leaves out
Instagram, X and the fallback: the app only shows platforms that have a
reader. YouTube goes through yt-dlp on Android only after the native route
is answered with the bot check, is refused by the media server, or has a
technical mismatch. Windows sets no
readers and keeps using the yt-dlp component. To move to another yt-dlp,
change its URL and SHA-256 in `cmd/keepin-mobile/fetch/main.go`, run the
fetch, which stops when a site it keeps (`fetch/trim.go`) needs a module it
leaves out, look up a post of Instagram and of X, and change
`bgWebVersion` in `cmd/keepin-mobile/botguard.go` to the version of its "web"
client.

`cmd/keepin-mobile/mp3` has a test that converts real recordings on a device,
from a shell and without the app. Build it with the NDK's compiler and give it
a folder of M4A and WebM files; one named `*.bad` must be refused:

```powershell
$env:GOOS = "android"; $env:GOARCH = "arm64"; $env:CGO_ENABLED = "1"
$env:CC = "$env:LOCALAPPDATA\Android\Sdk\ndk\28.2.13676358\toolchains\llvm\prebuilt\windows-x86_64\bin\aarch64-linux-android26-clang.cmd"
go test -c -o mp3.test ./cmd/keepin-mobile/mp3
adb push mp3.test /data/local/tmp/keepin-mp3/t; adb push samples /data/local/tmp/keepin-mp3/in
adb shell "cd /data/local/tmp/keepin-mp3 && chmod 755 t && mkdir -p tmp && TMPDIR=`$PWD/tmp KEEPIN_MP3_IN=`$PWD/in ./t -test.v"
```

The app checks for updates only when built with update keys, which `mygo
build` takes from `MYGO_LDFLAGS`; see [RELEASING.md](RELEASING.md).

### The Android app's data and pages

`cmd/keepin-mobile` has one file per page (`page_*.go`) in the shell of
`view.go`. The pages stay built and hidden, so each keeps its place. Words
stand side by side in Indonesian and English, through `tr`, and `trf` where
values go in (see [Languages](#languages)). Colors, type scale and
icons are `internal/ui`'s, shared with Windows.

In the app's private folder: `media/` holds the finished files,
`history.json`, `queue.json` and `settings.json` are the formats Windows
uses, and `pictures/` keeps a small JPEG per video, by the key of its history
entry, or by a hash of the file name for a file without one. A picture comes
from the platform at the first search, or from a frame of the file
(`KeepinPictures.kt`). `history-imported` tells that the files of a Keepin
older than 0.3.0 joined the history; they do so once. The chosen folder gets
copies: Keepin's own file is what the history plays.

To look at every page in several sizes, themes and languages without a phone:

```powershell
$env:KEEPIN_SHOTS = "C:\path\to\an\empty\folder"
go test -count=1 -run TestShots ./cmd/keepin-mobile
```

## Package layout

The shared core is pure Go and builds for Windows and Android alike. OS
code lives in adapters.

```
cmd/keepin/               Keepin.exe, the Windows app (a host)
cmd/keepin-engine/        command-line test tool (a host)
cmd/keepin/winres/        writes the icon and name of Keepin.exe, and its installer's icon
cmd/keepin-mobile/        the Android app (a host); phone/ is its Kotlin side,
                          python/ the Python that runs yt-dlp there, mp3/ the
                          MP3 converter, fetch/ gets what the APK carries
cmd/keepin-release/       the owner's offline release tool: keys, signing (host)
internal/ui/              MyGo screens, theme, fonts, icons (UI)
internal/varfont/         one weight out of a variable font, for Android (core)
internal/jobs/            the download queue (core)
internal/settings/        versioned settings file, atomic writes (core)
internal/i18n/            strings, numbers and dates in every language (core)
internal/engine/          one job, from link to verified file (core)
internal/platform/        shared media shape; youtube/ is the native client (core)
internal/platform/ytdlp/  TikTok, Instagram, Facebook, X and YouTube's fallback (core)
internal/platform/tikwm/  TikTok through tikwm.com, on Android (core)
internal/platform/facebook/ public Facebook pages, on Android (core)
internal/platform/webpage/ asks a public page once, for the readers below (core)
internal/platform/{bilibili,douyin,pinterest,rednote,shopee,threads}/ one site each, on every host (core)
internal/watch/           joins YouTube's two playlists for Windows' player (core)
internal/planner/         quality classes and option choice (core)
internal/transfer/        ranged HTTP download with checks and retries (core)
internal/media/mp4mux/    fragmented/progressive inputs → progressive MP4 (core)
internal/media/mp4check/  MP4 contract check (core)
internal/media/mp4probe/  reads a remote MP4's tracks before download (core)
internal/media/mp3check/  MP3 result check (core)
internal/media/webm/      WebM/Opus check (core)
internal/media/mp4test/   synthetic MP4 fixtures for tests (core)
internal/link/            link recognition, validation, bulk paste lines (core)
internal/fsutil/          safe names, no-overwrite claims, atomic writes (core)
internal/apperr/          stable error codes and messages (core)
internal/components/      approved yt-dlp, FFmpeg and Deno: consent, install, checks (core)
internal/tool/            how the core runs a component, through the host (core)
internal/update/          signed update manifests, channels, the daily check (core)
internal/releasenotes/    each release's notes, shown in What's New (core)
internal/history/         finished downloads, history.json (core)
internal/diag/            local diagnostics with nothing personal (core)
internal/owned/           ledger of the files Keepin made, the only ones it removes (core)
internal/hostfs/          desktop storage, data folder, Explorer, browser (OS adapter)
internal/hostexec/        runs a component in its own Job Object (OS adapter)
internal/selfupdate/      puts an update in place on close, takes it back (host)
internal/dataclean/       the uninstaller's removal of Keepin's own files (host)
internal/integration/     tests against the real publishers and platforms
internal/archtest/        keeps OS and UI code out of the core
installer/                Inno Setup script of the per-user installer
scripts/                  build and measurement scripts
updates/                  signed update manifests, one per channel
```

## Languages

`languages` in [`internal/i18n/languages.go`](../internal/i18n/languages.go)
lists the interface's languages, in the order the choice shows them. Indonesian
and English are written where a text is made; each further language has two
files, and shows the English text for what they lack:

| File | Holds | Key |
|---|---|---|
| `internal/i18n/lang_<code>.go` | Windows' texts, and what both apps share: errors, amounts, dates | the catalog's key; `error.<code>` for an error |
| `cmd/keepin-mobile/lang_<code>.go` | the Android app's texts | the English text, exactly as in the code |

To add a language, write both files after another language's, then add one line
to `languages` and one to `translations` in `cmd/keepin-mobile/text.go`.

This writes every text of both apps, with its Indonesian and English and the
translation there is, as JSON. Do not commit the file:

```powershell
$env:KEEPIN_LANG = "es"; $env:KEEPIN_TEXTS = "C:\path\es.json"
go test -count=1 -run TestWriteTexts ./cmd/keepin-mobile
```

Check the files, and see how many texts are missing, with:

```powershell
go test -count=1 -v -run TestTranslations ./internal/i18n ./cmd/keepin-mobile
```

- **Values** keep the formatting verbs of the English text, in its order.
  Number them to change the order: `%[3]d年%[2]s%[1]d日`.
- **There are no plural forms.** Word a count so that it reads right with any
  number, as "Files: %d".
- **`date.day`** takes the day, the month's name and the year. Write `month.N` as
  the month reads inside that date (Russian: `декабря`).
- **Keep it short** on the navigation (`nav.*`, and "Download", "Queue",
  "History" and "Settings" on Android), buttons and state names.
- **In the code,** give a sentence one text with its values in it, never pieces
  joined around them, and write both texts of `tr` out where they are used.

Set `TranslationsComplete` in `languages.go` to `true` once every file is full:
a missing text then fails the tests of both apps.

Figtree has no Cyrillic, Devanagari or Han. Windows draws them in Segoe UI,
Nirmala UI and Microsoft YaHei UI (`fontFor` in `internal/ui/theme.go`), Android
in its own fonts. The other typefaces to choose from (`internal/ui/fonts.go`) lack
some of these too and fall back the same way. To look at every language:

```powershell
$env:KEEPIN_SHOTS = "C:\path\to\an\empty\folder"
go test -count=1 -run "TestLanguageShots|TestShots" ./internal/ui ./cmd/keepin-mobile
```

## Colors, fonts and format tiles

- **Colors.** `tints` in [`internal/ui/theme.go`](../internal/ui/theme.go)
  holds Keepin's warm monochrome, the default, and four colors that keep its
  lightness. With *Follow the video's picture* on,
  [`internal/pictures/hue.go`](../internal/pictures/hue.go) finds the picture's
  main hue and `internal/ui/accent.go` makes the palette of it. `TestContrast`
  checks them all.
- **Fonts.** [`internal/ui/fonts.go`](../internal/ui/fonts.go) lists the
  choices; Figtree is the default. Android shows a variable font at its default
  weight only, so `internal/varfont` draws the weights out of it there.
- **Format tiles.** On Android a video's formats are tiles of one size, shared
  out over even rows (`rowsOf` in `cmd/keepin-mobile/page_download.go`).

## Release notes

Each released version has notes in
[`internal/releasenotes/notes.json`](../internal/releasenotes/notes.json),
in Indonesian and English (which the other languages show too), and a section in
[CHANGELOG.md](../CHANGELOG.md). A test keeps the two listing the same
versions. The app shows the notes in What's New and in *Settings →
Update history*.
