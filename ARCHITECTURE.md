# Keepin architecture

Keepin is one Go codebase for Windows (Phases 1–5) and Android (Phase 6, a
preview so far). This page says which code is shared, which is tied to an
operating system or a UI, and how the two meet.

The UI framework is **MyGo native UI** (`github.com/egoist/mygo/ui`), the
owner's decision recorded in PRD v1.2 (K03): drawn by MyGo on the GPU
(Direct3D 11 on Windows), with no WebView, Electron, React or Node.js at
run time. The comparison that preceded the decision is kept in
[docs/ui-framework-evaluation.md](docs/ui-framework-evaluation.md).

## Layers

```
┌───────────────────────────────────────────────────────────────┐
│ Hosts: cmd/keepin (Windows app)  cmd/keepin-engine (CLI)      │
│        cmd/keepin-release (owner's offline release tool)      │
│        cmd/keepin-mobile (Android app, preview)               │
├───────────────────────────────────────────────────────────────┤
│ UI (MyGo): internal/ui — screens, theme, fonts, icons         │
├───────────────────────────────────────────────────────────────┤
│ OS adapters and host packages: internal/hostfs (storage,      │
│   data folder, Explorer), internal/hostexec (components in    │
│   Job Objects), internal/selfupdate (apply on close, roll     │
│   back), internal/dataclean (uninstall's data removal)        │
├───────────────────────────────────────────────────────────────┤
│ Shared core (pure Go, identical on every OS)                  │
│   engine · platform/youtube · platform/ytdlp · planner        │
│   transfer · media/mp4mux · media/mp4check · media/mp4probe   │
│   media/mp3check · media/webm · components · tool             │
│   link · fsutil · apperr · platform                           │
│   jobs (queue, queue.json) · history · settings · i18n        │
│   update (signed manifest, daily check) · diag (local logs)   │
│   owned (ledger of Keepin's own files) · pictures (JPEG       │
│   thumbnails of the queue and history)                        │
└───────────────────────────────────────────────────────────────┘
```

**Shared core.** Everything that decides what is downloaded and how it
becomes a correct file: link recognition, metadata extraction, format
selection, ranged downloads with retries and cancellation, native MP4
muxing and checks, error codes, the job pipeline, and the optional
components' approval, install and checks. It imports only the Go standard
library, mp4ff and, for the OpenPGP signature of yt-dlp's checksums,
ProtonMail's go-crypto. It never starts a process: it runs a component
through `tool.Runner`, which the host supplies. Progress reaches the host through a
callback, cancellation through `context.Context`, and storage through the
`engine.Storage` interface. It knows no UI framework and no OS API.

**OS adapters.** Code that only one system has, selected by build
constraints (`_windows.go`, `//go:build !windows`). Today that is
`internal/hostfs`: the Downloads folder (`SHGetKnownFolderPath`), free
space, the hidden job folder and the atomic move into the final name
(`MoveFileEx`), Keepin's data folder (`%LOCALAPPDATA%\Keepin`), the
settings file's replace, showing a file in Explorer, and the Shell's
thumbnail of a saved video, from which `pictures.Store.Fill` makes the
pictures the history lacks. It implements
`engine.Storage` for desktops. `internal/hostexec` is the desktop's
`tool.Runner`: it starts a component's verified executable with separate
arguments, no console and a minimal environment, created suspended and
put in its own Job Object before it runs, so canceling a job, a tool
leaving a process behind, or Keepin exiting ends the whole process tree.

**Core state for the UI (Phase 2).** `internal/jobs` runs the queue: at
most four jobs at once (two lookups), ordered snapshots throttled to
250 ms for bytes and immediate for state changes, speed and ETA, cancel,
retry, duplicates and a choice when the preferred quality is missing.
`internal/settings` keeps the settings in a versioned JSON file written
atomically (temporary file, sync, read back, replace); a damaged file
gives the defaults and an error to show, and is kept as
`settings.json.damaged` by the first save; one that cannot be read gives
the defaults too, and is read again before a change is saved to it; a newer
schema is never overwritten. `internal/i18n` holds the interface's strings in every language and
number formats. `internal/link` splits pasted text into lines for bulk
paste. None of these import MyGo, so Android can reuse them.

**Hosts and UI.** Programs that wire the core and adapters together and
present them: `cmd/keepin` (the Windows app, Phase 2) and the Phase 1 test
CLI now, the Android app in Phase 6. `internal/ui` is the MyGo view: it
gets the engine, the job manager, the settings store and host functions
(folder dialog, Explorer, window appearance) through `ui.Deps`, so it is
tested with fakes in MyGo's headless `ui.Tester`. A host chooses the `Storage`, the HTTP clients, and
the UI. MyGo is a dependency of the UI and host packages only; it also
offers desktop services (tray, notifications, dialogs, single instance,
updates) that may serve as adapters where PRD rules allow.

**Distribution (Phase 5).** `internal/update` (core) verifies the release
manifest: Ed25519 signatures by keys built into `Keepin.exe` with a
threshold, expiry, a version that only rises, no older app, HTTPS only, the
artifact's size and SHA-256; it keeps the last valid manifest and the
state in `updates\update.json`. Stable uses `manifest.json` and Beta uses
`manifest-beta.json`. Each channel keeps its own highest accepted serial.
A final version follows Stable and a pre-release Beta; a start on another
channel than the last clears the offer and the pending download. The host
schedules checks after the window opens. `internal/releasenotes` supplies
embedded bilingual notes for What's New and the update history. Settings
retain up to 20 version changes locally. `internal/selfupdate` (host) puts a
verified download in place when Keepin closes with no job unfinished:
the new file is run once with `-keepin-probe` and must answer the
manifest's version, is copied beside `Keepin.exe` and swapped in with two
renames (`Keepin.exe.prev` stays as the last valid copy); each start of
the new version is counted in `updates\apply.json` until it shows its
window for 10 s or closes normally, and after two that do not it is taken
back and that release refused. It works the same for the installed copy
and the portable EXE. `internal/dataclean` (host) is what the uninstaller
runs through `Keepin.exe -keepin-remove-data` when the user asks: only
the files Keepin manages go. `cmd/keepin-release` makes the owner's key
pair offline and signs a release's manifest after asking the build its
version. `internal/diag` (core) keeps a local log of codes, platforms,
stages and versions only.

**Keepin's own files (Codex reviews RC2-01, RC2-02, RC3-01, RC3-02, RC4-01, B1-01).**
Keepin removes only files it can prove it made (PRD 10.1). `internal/owned`
keeps the data folder's ledger, `owned.json`. A file is entered before
Keepin creates it, and sealed with its size and SHA-256 once complete. It
counts as Keepin's only while the ledger holds it, it is reached without
a link or junction, and its content proves it. A file still being written
is proven by the size and SHA-256 of the bytes Keepin confirmed writing
(recorded after each sync of a download), only while it holds exactly
those bytes, or by the content it replaces. A matching start proves
nothing about bytes after it. Its time
proves it only while Keepin is writing it. Each writer confirms what it
wrote before it closes the file, then tells the ledger (`Closed`). From
then on, in the same run as after a stop, a file put at the same path is
someone else's, and a download goes on, or goes, only while it still holds
Keepin's bytes. A new file that got no byte is removed as it closes.
When Keepin closes, component downloads stop as the download jobs do,
confirming all they wrote, so the next start goes on from them; a
Keepin ended by force between two confirms leaves its partial whole,
and the download starts over. The download of an update stops too, with
nothing left of it; what a Keepin ended by force left of one goes once the
same release is downloaded and verified, and starts with exactly its bytes.

The state files (`settings.json`, `history.json` and the rest) are written
through a copy named `.<name>-<random>-<SHA-256 of its content>.tmp`. A
copy a stop leaves behind is removed, at the next load or at uninstall,
only when its content still has that hash; a file merely named alike is
never removed.

The component manager and the update checker go through the ledger.
Component files installed before the ledger existed are proven by their
record in `components.json` with a matching hash. The start-up sweep,
upgrades, Hapus and the uninstall clean-up remove nothing else, and a
folder is removed only when it is empty.

A file Keepin cannot prove is its own but which sits at a path Keepin
needs (a changed component file, a partial download an earlier version
left, a damaged update download) is never removed and never blocks: it
is moved whole into `staging\kept\` and the work goes on. A damaged
ledger is kept as `owned.json.damaged` and a new one starts; a ledger
from a newer Keepin is held as it is, never written over, and only the
files this run made count as Keepin's.

yt-dlp and Deno keep their caches in a private temporary folder per run,
outside the data folder, which is removed once the run ends.

**yt-dlp gate (PRD v1.4).** yt-dlp is required for every search and
download. The gate is in the app and the queue, not in the engine:
`ui.Model.ytReady` holds a lookup before any platform is contacted, and
`jobs.Manager.Required` holds every lookup, transfer, retry and resume,
restored jobs too, until `components.Status.Usable`; they go on exactly
once when it is. `components.Manager.Verify` checks the installed files'
hashes at start off the window's thread, running no process.

## Rules

1. The core has no file selected by OS or architecture, and imports no
   `golang.org/x/sys/windows`, `golang.org/x/sys/unix`, `os/exec`,
   `os/signal`, cgo, `internal/hostfs`, or UI framework (MyGo, purego, or
   the previously evaluated Gio).
   `internal/archtest` fails the tests when this breaks.
2. A new OS need gets an interface in the core package that uses it, at
   the moment the core needs it, and an implementation in an adapter. No
   interface is added ahead of its first use.
3. Signed media URLs, tokens and cookies live in memory only and never
   reach logs or errors, on every OS.

## Interfaces, now and planned

| Need | Now | Planned home | Phase |
| --- | --- | --- | --- |
| Storage of results | `engine.Storage`, `hostfs.Local` on the desktop and, in the app's private folder, on Android; `phone.Gallery` copies a result to MediaStore | — | 1 / 6 |
| HTTP and DNS | `*http.Client` fields on `engine.Engine` and `youtube.Client` | host may pass its own dialer (Android DNS, proxies) | 1 / 6 |
| Atomic JSON state | `settings.Store` with `Replace` from `hostfs` (Phase 2) | same pattern for queue and history | 2 / 4 |
| External tools (yt-dlp, FFmpeg, Deno) | `tool.Runner`, desktop `hostexec.Runner` (Job Objects); `components.Manager` approves, installs and leases them | Android carries yt-dlp and converts MP3 itself (see below) | 3 |
| Clipboard, Explorer, folder dialog | MyGo clipboard (`OnPaste`), `hostfs.Reveal`, `mygo.Dialog.Open` in `cmd/keepin` | — | 2 |
| Notifications | — | UI host | later |
| Self-update | `update.Checker` (core) and `selfupdate.Updater` (host, file renames) | Android: `update.Checker` too, then the system's installer (`phone.Install`) | 5 / 6 |
| Uninstall data removal | `dataclean.Remove` (host) via `Keepin.exe -keepin-remove-data` | — | 5 |
| Background work | Android: `KeepinDownloadService`, a dataSync foreground service in the host (`cmd/keepin-mobile/phone`) | — | 6 |
| Components | `components.Manager` with the manifest embedded in Keepin.exe; `Verify` at start | component updates ship with Keepin's own | 3 / 5 |

## Portability checks

- `GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build` and `go vet` pass on
  every `internal/...` package except `internal/ui` (MyGo needs cgo on
  Android, through purego, and is built there by its own toolchain), and every core package's test binary links for
  android/arm64 (not yet run on a device).
- `linux/arm64`, `darwin/arm64` and `windows/arm64` build.

## Android (Phase 6)

`cmd/keepin-mobile` is the Android host: MyGo native UI over the shared
core, built into an APK by the MyGo CLI with the Android SDK, the NDK and
JDK 17 (`mygo.json`, [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md)).

- **No downloaded tools.** Android does not let an app run binaries it
  downloads (W^X for app data since Android 10), so there is no component
  manager. TikTok and Facebook have readers in Go (`Engine.Readers`), beside
  those every host has (`internal/engine/readers.go`);
  Instagram and X go through a Python and yt-dlp inside the APK.
- **MP3.** `Engine.MP3` is the host's own converter.
  `cmd/keepin-mobile/mp3` decodes with Android's codecs (NdkMedia) and
  encodes with LAME, linked into the app. The engine checks the result as it
  checks FFmpeg's. A build without LAME does not offer MP3.
- **Updates.** `update.Checker` with `Product: update.Android` follows
  `updates/android-stable.json` or `android-beta.json`. The channel's name is
  inside the signed bytes, so neither product takes the other's release
  although one set of keys signs both. The APK's size and SHA-256 are
  checked, then Android's installer checks its signature against the
  installed app's and asks the user. A build without keys checks nothing.
- **Queue.** `jobs.Manager` runs the downloads as on Windows, one transfer
  at a time, with `queue.json` in the app's private folder. A job that
  Android cut off by ending the process comes back paused, with what it
  saved. At start, `sweep` removes the job folders and empty names no saved
  job uses.
- **Storage.** Results go to `media/` in the app's private folder, which is
  removed with the app. *Simpan ke galeri* copies one into Movies/Keepin or
  Music/Keepin through MediaStore (Android 10 and later, no permission);
  older systems use the document picker.
- **Phone side.** `cmd/keepin-mobile/phone` is a MyGo plugin in Kotlin: the
  foreground service with its notification and pause button, MediaStore,
  and the Share sheet's target for text. A shared link is looked up; nothing
  is downloaded before the user chooses. The service holds a wake lock only
  while the queue works. Android 15 ends it after six hours, which pauses
  the downloads.
- **Network.** Go's own HTTP client, with cgo for the system's DNS.
