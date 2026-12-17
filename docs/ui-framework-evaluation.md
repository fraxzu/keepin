# UI framework evaluation: Gio vs MyGo (historical)

> **Decision (owner, PRD v1.2 K03):** Keepin Desktop uses **MyGo native UI**
> (`github.com/egoist/mygo/ui`). This page keeps the evaluation that
> preceded the decision, as delivered with the Phase 1 handoff on
> 17 December 2026, unchanged in its numbers. It is no longer an open
> comparison.

Measured on the Phase 1 reference machine: Intel Core i3-1215U (6 cores /
8 logical), 19.7 GB RAM, Windows 11 Pro build 26300, Intel UHD + NVIDIA
GeForce MX550, Balanced power plan, 1280×720 logical at 150% scale, Go
1.27.4.

## Real benchmark (equivalent minimal windows)

Both apps show a heading and a single-line link input in a 960×680 window,
built with `CGO_ENABLED=0 -trimpath -ldflags "-s -w -H windowsgui"`. Gio
v0.10.3; MyGo v1.0.0-beta.13, native UI without a webview. The sources
lived outside the repository.

| Metric | Gio | MyGo | Method |
| --- | --- | --- | --- |
| EXE size | **8,536,576 B** | 12,913,152 B | |
| Linked modules | 8 | 5 | `go version -m` |
| Window shown (start → `MainWindowHandle`) | median 201 ms, P95 1,068.5 ms | median **123.6 ms**, P95 **311.7 ms** | 11 launches; window creation, **not** the PRD's full interactive criterion |
| Private RAM idle (P95 WS-Private) | 61.2 / 61.6 MB | **43.8 / 41.4 MB** | 2 runs; settle 15 s, then 30 samples at 1 s (shorter than PRD 12.2) |
| Total working set (P95) | 92.9 / 93.4 MB | 90.2 / 80.8 MB | includes GPU driver memory |
| Private bytes (P95) | **99.5 / 100.8 MB** | 118.3 / 114.7 MB | |
| CPU idle | 0.0102% / 0% | 0% / 0% | counter resolution ~15.6 ms |

GPT Codex's independent size probe, with Keepin's engine linked
(Lookup, Thumbnail, Run): **Gio 6,725,120 → 13,000,704 B; MyGo
12,911,616 → 16,483,328 B.** Size only, not a usable app.

## Facts from source and documentation (not benchmarks)

| Aspect | Gio v0.10.3 | MyGo v1.0.0-beta.13 |
| --- | --- | --- |
| Native GPU rendering | Direct3D 11 on Windows; own renderer | Direct3D 11 on Windows; Metal, Vulkan/OpenGL elsewhere (docs) |
| Windows + Android | Both; APK via `gogio` (SDK + NDK) | Both; APK via the MyGo CLI (SDK + NDK + JDK 17; Bun build-time only); proven by MixMusic |
| cgo | None on Windows; yes on Android | None on Windows (verified by building); yes on Android/iOS |
| Windows accessibility (Narrator / UIA) | No UI Automation provider found in the v0.10.3 source; semantics exported only in `os_android.go` | UIA implementation present (`internal/windows/surface_access.go`); docs name Narrator and NVDA; **not yet tested with Narrator** |
| UI model | Immediate mode; every component hand-built | Retained with signals, flexbox/grid, many ready widgets close to Astryx's inventory; custom drawing possible |
| License | Unlicense OR MIT (+ go-text Unlicense OR BSD-3) | MIT (+ purego Apache-2.0) |
| Maturity | Since 2019, v0.x API changes, wider community | Young (2026, beta), mostly one maintainer; used by MixMusic |

## Not measured

APK size, Android RAM and startup, and the cost of building Keepin's
Astryx components in each framework.
