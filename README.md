<p align="center"><strong>English</strong> · <a href="README.id.md">Bahasa Indonesia</a> · <a href="README.es.md">Español</a> · <a href="README.ru.md">Русский</a> · <a href="README.hi.md">हिन्दी</a> · <a href="README.pt-BR.md">Português (Brasil)</a> · <a href="README.zh-CN.md">简体中文</a></p>

<div align="center">

<img src="docs/images/keepin-mark.svg" alt="Keepin's mark: a download arrow in a rounded square" width="96" height="96" />

# Keepin

### Save videos and audio from the web, on your own computer or phone.

A lightweight, native downloader for Windows and Android. Paste a link from YouTube,
TikTok, Instagram, Facebook, X or seven more sites, choose a quality, and get
a file that plays everywhere. No account, no ads, no telemetry.

[![CI](https://github.com/fraxzu/keepin/actions/workflows/ci.yml/badge.svg)](https://github.com/fraxzu/keepin/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/fraxzu/keepin?include_prereleases&label=release)](https://github.com/fraxzu/keepin/releases)
[![Downloads](https://img.shields.io/github/downloads/fraxzu/keepin/total)](https://github.com/fraxzu/keepin/releases)
[![Go](https://img.shields.io/github/go-mod/go-version/fraxzu/keepin)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Android-0078D4)](#download)
[![License: MIT or GPL-3.0](https://img.shields.io/badge/license-MIT%20or%20GPL--3.0-blue)](#license)

[**Download**](#download) · [**Features**](#features) · [**Install**](#install) · [**Android**](#android) · [**Updates**](#updates) · [**Build from source**](#build-from-source) · [**Changelog**](CHANGELOG.md) · [**Security**](SECURITY.md)

<br />

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/download-dark.png" />
  <img src="docs/images/download-light.png" alt="Keepin's Download screen: a YouTube link looked up, with its picture, title, length and the qualities it offers, from 4K AV1 to 480p H.264, each with its size" width="880" />
</picture>

</div>

> [!NOTE]
> Read the [known issues](#known-issues) before you install.

## Why Keepin

- **Everything stays on your device.** No account, no server of its own,
  no analytics and no telemetry. Keepin talks to the platforms you download
  from, and to a component's publisher only when you agree to install that
  component. On Android it finds TikTok videos through tikwm.com. Builds with update keys also contact GitHub for release checks.
- **Files that play everywhere.** YouTube video is saved as a progressive
  MP4 that common players, galleries and WhatsApp open, without
  re-encoding. Every result is checked before it gets its name.
- **See before you save.** Each link shows the qualities the video really
  offers, up to 4K, with resolution, codec, frame rate and size.
- **Small and native.** One Go program that draws its own window on the
  GPU with [MyGo](https://github.com/egoist/mygo). There is no browser
  engine inside it. The Windows executable is about 23 MB, and it idles near
  0 % CPU. The APK is about 19 MB.
- **Careful with your files.** Keepin removes only the files it can prove
  it made. Your media is never deleted, including when you uninstall.
- **Free and open source,** under the MIT license or the GPL 3.0.

## Features

These are the Windows app's; [Android](#android) has its own list below.

- **Twelve platforms.** YouTube, Threads, Pinterest, Douyin, Bilibili,
  Bstation, Shopee Video and RedNote are read natively in Go. TikTok,
  Instagram, Facebook and X go through
  [yt-dlp](https://github.com/yt-dlp/yt-dlp), which Keepin sets up with your
  consent at the first start. [What each one gives](#platforms).
- **A player of its own.** Watch what you saved inside Keepin, and many
  videos before you save them.
- **A queue for many links.** Paste several links, one per line. Each is
  queued with your preferred quality, and you can pause, resume, cancel,
  retry and run up to four downloads at once. A download stopped by a
  pause, a lost connection or closing Keepin goes on from the bytes already
  saved.
- **Audio.** Save M4A or WebM/Opus, or MP3 with the optional FFmpeg.
- **History** of finished downloads by day, with search, a platform filter
  and *Open folder*. You can turn it off.
- **Optional components only with your consent.** yt-dlp, FFmpeg and Deno
  are downloaded from versions Keepin approves, with their size shown first
  and their official checksums verified before they run.
- **Updates.** Signed release manifests, verified downloads, automatic
  rollback, and What's New after each update.
- **Built for everyone.** Seven interface languages, light and dark themes,
  full keyboard use (`Ctrl+L`, `Ctrl+J`, `Ctrl+H`, `Ctrl+,`), screen
  reader labels, and layouts from 560 px wide at any display scale.

<table>
  <tr>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/queue-dark.png" />
        <img src="docs/images/queue-light.png" alt="The Queue screen: two films downloading with their pictures, speed and time left, one paused and one waiting its turn" />
      </picture>
      <p align="center"><sub>The queue</sub></p>
    </td>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/whatsnew-dark.png" />
        <img src="docs/images/whatsnew-light.png" alt="The What's New dialog shown after an update, listing what changed in Keepin 0.5.0" />
      </picture>
      <p align="center"><sub>What's New after an update</sub></p>
    </td>
  </tr>
</table>

## Download

**[Keepin 0.5.4 for Windows and Android](https://github.com/fraxzu/keepin/releases/tag/v0.5.4)**

| System | Package | Size | Use it for |
| --- | --- | ---: | --- |
| Windows | [`Keepin-0.5.4-portable.zip`](https://github.com/fraxzu/keepin/releases/download/v0.5.4/Keepin-0.5.4-portable.zip) | 9.43 MB | **Recommended.** Extract to a folder of its own and run `Keepin.exe`. |
| Windows | [`Keepin-Setup-0.5.4.exe`](https://github.com/fraxzu/keepin/releases/download/v0.5.4/Keepin-Setup-0.5.4.exe) | 8.91 MB | Installs for your Windows account without administrator rights, with a Start menu entry. |
| Android | [`keepin-0.5.4.apk`](https://github.com/fraxzu/keepin/releases/download/v0.5.4/keepin-0.5.4.apk) | 18.7 MB | Phones with Android 8 or later and ARM64. See [Android](#android). |
| | [`SHA256SUMS`](https://github.com/fraxzu/keepin/releases/download/v0.5.4/SHA256SUMS) | — | Checksums of the packages. |

Both Windows packages contain the same app. [All releases](https://github.com/fraxzu/keepin/releases)

**Requirements** — an internet connection, and Windows 10 or 11, 64-bit, or
Android 8 or later on an ARM64 phone. On Windows, at the first start Keepin asks your permission to download yt-dlp
(23.68 MB), which it needs to look up and download media.

### Verify your download

Compare the SHA-256 of the file with `SHA256SUMS`. In PowerShell, in your
downloads folder:

```powershell
Get-FileHash -LiteralPath '.\Keepin-0.5.4-portable.zip' -Algorithm SHA256
```

| File | SHA-256 |
| --- | --- |
| `Keepin-0.5.4-portable.zip` | `521b9b2b0e82faa4717bb260f4f7bbf501d48a06e8096c28d348e595568b38f7` |
| `Keepin-Setup-0.5.4.exe` | `c324fc00a4e7554d3419ea6e7a3a548ffc8ded3d46a5dec5bc66e126ecc960af` |
| `keepin-0.5.4.apk` | `1bc9b8215de2c546132dba512da0bb11e1238059f79de448c4611be82a978033` |

If the values differ, do not run the file.

### Windows SmartScreen

Keepin is free and its packages are not yet signed with an Authenticode
certificate, so SmartScreen or your browser may warn that the app is
unrecognized.
- Check the SHA-256 first, as above.
- Use the official downloads linked above.
- Keep SmartScreen, Microsoft Defender and your antivirus turned on.
- If Windows reports a threat, or your organization blocks the app, do not
  install it.

## Install

- **Portable (recommended).** Extract the ZIP to a new folder and run `Keepin.exe`.
- **Installer.** Run `Keepin-Setup-0.5.4.exe`. Keepin is installed
  for your account in `%LOCALAPPDATA%\Programs\Keepin` and appears in the
  Start menu.
- **First start.** *Siapkan Keepin untuk mengunduh* shows yt-dlp's
  publisher, version and size. *Pasang & Lanjutkan* downloads and verifies
  it. *Nanti* opens Keepin with downloads held until you install it from
  Settings.
- **Your data.** Settings, the queue and history live in
  `%LOCALAPPDATA%\Keepin`, for both packages. Media is saved to
  `Downloads\Keepin`, or a folder you choose.
- **Uninstall.** Use *Settings → Apps* in Windows. Keepin keeps its data
  unless you ask, and then removes only the files it manages, never your
  media.

## Platforms

Keepin reads what a site shows to anyone, signed out. It does not sign in,
does not solve checks that a person is there, and does not open private, paid
or protected videos.

| Platform | Good to know |
| --- | --- |
| YouTube | Up to 4K. One video per link, no playlists or live streams. |
| TikTok | Up to 1080p. Episodes of TikTok's own short dramas are not given to signed-out visitors. |
| Instagram, Facebook, X | Public posts with one video. |
| Threads | Public posts with one video. |
| Pinterest | Video pins uploaded to Pinterest. |
| Douyin | Public videos, share links included. |
| Bilibili | 480p, the most the site gives signed out. A link with `?p=2` saves that part. |
| Bstation | Up to 720p. Episodes for members are not given. |
| Shopee Video | One file, with Shopee's mark and end card in the picture. Tried with links from Indonesia. |
| RedNote | Experimental. Many posts open only in its app or with a fresh share link. The mark stays in the picture. |

## Android

The same engine with an app of its own for phones, also drawn natively with
MyGo. It needs Android 8 or later on an ARM64 phone.

- The same twelve platforms, with the video's picture before you save.
  Facebook posts must be public.
- A player for what you saved, and a notice when a new version is out.
- Video, or audio as M4A, WebM/Opus or MP3. MP3 is converted on the phone.
- A queue with pause and resume that goes on in the background, and after the
  app was closed or the connection was lost.
- Links from other apps through the Share sheet, a history with search, and
  copies to the gallery (Android 10 and later) or a folder you choose.
- Seven languages (Indonesia, English, Español, Русский, हिन्दी,
  Português (Brasil) and 简体中文), light and dark.

<table>
  <tr>
    <td width="33%">
      <img src="docs/images/android-download.png" alt="Keepin for Android, the Download page in Indonesian: a YouTube link looked up, with its picture, title and length" />
      <p align="center"><sub>Download</sub></p>
    </td>
    <td width="33%">
      <img src="docs/images/android-formats.png" alt="The same page further down: the qualities the video offers, from 4K at 60 frames per second to 144p, each with its size" />
      <p align="center"><sub>Formats</sub></p>
    </td>
    <td width="33%">
      <img src="docs/images/android-colors.png" alt="Keepin for Android, Settings in Indonesian: the theme, five colors, and the switch that takes the accent color from the video&#39;s picture" />
      <p align="center"><sub>Colors</sub></p>
    </td>
  </tr>
</table>

To install, open the APK on the phone and allow your browser or file manager
to install apps. Downloads are kept inside Keepin until you copy them out, and
go with it when you remove it. The app has been tested on one phone with
Android 15 and, for the most part, on an Android 9 emulator; Android 8 and 10
to 14 are untested.

## Updates

**0.5.0-beta.1 does not check for updates:** install a newer version by hand
once.

- **Nothing to choose.** A final version such as 0.5.4 is offered the next
  final version. A pre-release such as 0.6.0-beta.1 is offered newer
  pre-releases as well, up to the final version. Up to 0.5.1, *Settings →
  Updates* had a choice of Stable or Beta; it is no longer used.
- **Signed and verified.** Keepin reads a signed manifest from this
  repository ([`updates/`](updates/)). The manifest is signed with Ed25519
  keys whose public halves ship inside Keepin. The release it names is
  downloaded from this repository's GitHub Releases and verified by size and
  SHA-256.
- **Applied safely.** On Android the system's installer asks you to confirm.
  On Windows an update is put in place when Keepin closes with no
  download unfinished. A version that does not start is taken back
  automatically.
- **Daily checks** run while Keepin is open. Failed checks can retry after an hour.
  A new version is offered at the top of the Download page: on Android until
  you install it, on Windows until it is downloaded or you close the notice.
  On Android one also runs about once a day while Keepin is closed, and shows
  a notification when a new version is out.
  You can turn automatic checks off and use *Check now* instead.
- **What's New** appears once after an update. *Update history* lists the
  versions your computer ran and the notes of every release.

<table>
  <tr>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/settings-updates-dark.png" />
        <img src="docs/images/settings-updates-light.png" alt="Settings, Updates: automatic checks turned on, Keepin up to date with Check now, then What's new and Update history" />
      </picture>
      <p align="center"><sub>Settings → Updates</sub></p>
    </td>
    <td width="50%">
      <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/update-history-dark.png" />
        <img src="docs/images/update-history-light.png" alt="The Update history screen: the versions this computer ran, then the release notes of every version, the installed one marked" />
      </picture>
      <p align="center"><sub>Update history</sub></p>
    </td>
  </tr>
</table>

## Known issues

- The packages are not Authenticode-signed, so Windows may warn before
  running them.
- So far Keepin has been tested on Windows 11; Windows 10 is not yet
  tested. Android was tested on one phone with Android 15 and, for the
  most part, on an Android 9 emulator.
- YouTube sometimes asks to verify that you are not a bot, or refuses a
  download that began, on Windows and Android alike. Keepin then tries the
  video once through yt-dlp, without an
  account or cookies. If that is refused too, it stops; try again later. It
  cannot get past a block of your whole network address.
- If Keepin is ended abruptly (a crash, a power loss, or ending it in Task
  Manager) while it downloads a component, that download starts over.
  Closing Keepin normally keeps it.
- The first launch from a new location can use about 80 MB of private
  memory.

Each [release](https://github.com/fraxzu/keepin/releases) lists its own limits.

## Privacy

Keepin has no account, no ads, no analytics and no telemetry. Diagnostics
stay on your device. They record error codes, platforms, stages and
versions, never links, titles or paths. You can view and export them in
Settings before you share anything.

The Android app finds TikTok videos through tikwm.com, so that service
receives the TikTok links you look up there. When it does not answer, Keepin
asks TikTok itself. The Windows app does not use tikwm.com.
Android's backup leaves Keepin's data out.

## Build from source

For the Windows app you need Windows 10 or 11 x64 and [Go 1.27.5](https://go.dev/dl/) or later.
No C compiler is needed.

```powershell
git clone https://github.com/fraxzu/keepin.git
cd keepin
go test ./...                      # offline unit and integration tests
powershell -File scripts\build.ps1 # dist\Keepin.exe and the tools
```

A build without update keys never checks for updates. See
[docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) for the full setup: tests, the
race detector, the Android app, screenshots and the
installer. [ARCHITECTURE.md](ARCHITECTURE.md) explains the layers, and
[docs/RELEASING.md](docs/RELEASING.md) the release process.

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first.
Please report security issues privately, as [SECURITY.md](SECURITY.md)
describes, not in public issues.

## Responsible use

Only download media you have the right to save, and follow each platform's
terms of service, including
[YouTube's](https://www.youtube.com/static?template=terms).

## License

Keepin is licensed under the [MIT License](LICENSE-MIT) **or** the
[GNU General Public License v3.0 only](LICENSE-GPL), at your option
(`SPDX-License-Identifier: MIT OR GPL-3.0-only`).
- The fonts in `internal/ui/fonts/` stay under the SIL Open Font License 1.1.
- Third-party components are listed in
  [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
- See [docs/LICENSING.md](docs/LICENSING.md) for what each license covers.
- The screenshots are of Keepin 0.5.0 itself. The films in them are
  [Blender's open movies](https://studio.blender.org/films/), shared under
  Creative Commons Attribution licenses.

Keepin is built with [MyGo](https://github.com/egoist/mygo),
[mp4ff](https://github.com/Eyevinn/mp4ff) and the Go standard library, and
works with [yt-dlp](https://github.com/yt-dlp/yt-dlp),
[FFmpeg](https://ffmpeg.org/) and [Deno](https://deno.com/).
