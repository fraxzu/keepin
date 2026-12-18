# Keepin architecture

Keepin is one Go codebase meant for Windows first (Phases 1–5) and Android
later (Phase 6). This page says which code is shared, which is tied to an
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
│        later: Android MyGo app (Phase 6)                      │
├───────────────────────────────────────────────────────────────┤
│ UI (MyGo): internal/ui — screens, theme, Figtree, icons       │
├───────────────────────────────────────────────────────────────┤
│ OS adapters (build constraints): internal/hostfs              │
│   (storage, data folder, Explorer), internal/hostexec         │
│   (components in Job Objects)                                 │
│   later: notifications, background work, updates              │
├───────────────────────────────────────────────────────────────┤
│ Shared core (pure Go, identical on every OS)                  │
│   engine · platform/youtube · platform/ytdlp · planner        │
│   transfer · media/mp4mux · media/mp4check · media/mp4probe   │
│   media/mp3check · media/webm · components · tool             │
│   link · fsutil · apperr · platform                           │
│   jobs (queue) · settings · i18n                              │
│   later: queue and history persistence (Phase 4)              │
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
settings file's replace, and showing a file in Explorer. It implements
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
gives the defaults and an error to show, and a newer schema is never
overwritten. `internal/i18n` holds the Indonesian and English strings and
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
| Storage of results | `engine.Storage`, desktop `hostfs.Local` | Android: app folder or MediaStore adapter | 1 / 6 |
| HTTP and DNS | `*http.Client` fields on `engine.Engine` and `youtube.Client` | host may pass its own dialer (Android DNS, proxies) | 1 / 6 |
| Atomic JSON state | `settings.Store` with `Replace` from `hostfs` (Phase 2) | same pattern for queue and history | 2 / 4 |
| External tools (yt-dlp, FFmpeg, Deno) | `tool.Runner`, desktop `hostexec.Runner` (Job Objects); `components.Manager` approves, installs and leases them | Android has none (see below) | 3 |
| Clipboard, Explorer, folder dialog | MyGo clipboard (`OnPaste`), `hostfs.Reveal`, `mygo.Dialog.Open` in `cmd/keepin` | — | 2 |
| Notifications | — | UI host | 4 |
| Background work | — | Android foreground service in the host | 6 |
| Components and updates | `components.Manager` with the manifest embedded in Keepin.exe | signed online manifest (Phase 5); Android updates by APK | 3 / 5 |

## Portability checks

- `GOOS=android GOARCH=arm64 CGO_ENABLED=0 go build` and `go vet` pass on
  every `internal/...` package except `internal/ui` (MyGo needs cgo on
  Android, through purego, and is built there by its own toolchain), and every core package's test binary links for
  android/arm64 (not yet run on a device).
- `linux/arm64`, `darwin/arm64` and `windows/arm64` build.

## Android notes for Phase 6

- **No external tools.** Android does not let an app run binaries it
  downloads (W^X for app data since Android 10), so yt-dlp, FFmpeg and
  Deno are not available as on Windows. The YouTube native route is shared;
  TikTok, Instagram, Facebook, X and MP3 need another approach there.
- **Storage.** Results go to the app's folder or to the system's
  Downloads through MediaStore, which `engine.Storage.Publish` covers; the
  job's temporary files stay in the app's own storage.
- **Background.** Long downloads need a foreground service with a
  notification, or Android stops the process.
- **Network.** Phones meter mobile data; DNS and certificates must be
  verified on a device for the build mode chosen (cgo or not).
- **UI and build.** MyGo builds APKs with the Android SDK, NDK and JDK 17
  through its CLI (cgo on phones; Bun is a build-time tool only), as
  MixMusic does.
