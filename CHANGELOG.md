# Changelog

All notable changes to Keepin are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
From 0.5.0 on, versions are plain numbers (0.5.0, 0.5.1, 0.6.0); the
releases before it carried `-beta.N`. The
notes the app shows for each version live in
[`internal/releasenotes/notes.json`](internal/releasenotes/notes.json); a test
keeps every version there listed here.

## [Unreleased]

### Fixed

- Windows and Linux: the pointer turns into a hand over buttons, tabs,
  switches, lists, sliders and other controls. The buttons of confirmation
  dialogs and the items of most dropdown lists keep the arrow.
- Instagram: a post of pictures without a video ended in an error. Its
  pictures are saved, all of them or the ones you choose.
- Windows and Linux: the history keeps the creator of a download, so that the
  search finds it by that name and the preview shows it. Entries saved before
  this stay without one.
- A secure connection that cannot be verified, as when an antivirus or an
  office network inspects HTTPS or the clock is wrong, is told as a connection
  problem and tried again, no longer as a refusal by the platform.
- Threads: a link from the app's own Share, `threads.com/share/…`, was called
  invalid. Keepin follows it to its post.

## [0.6.0] - 2026-12-30

### Added

- Posts of pictures are saved as pictures: Douyin notes, slides and live
  photos, TikTok slideshows and RedNote posts. A live photo is saved with its
  short clip. One download takes the whole post, or only the pictures you
  choose, each in the best quality the site offers and under its real type
  (JPEG, WebP, PNG, HEIC or AVIF).
- A saved post is one entry in the queue and the history. Its preview goes from
  picture to picture. On Android, sharing, copying, deleting and saving to the
  gallery, under *Pictures/Keepin*, take all of its files.
- Ten more interface languages: Malay, Vietnamese, Thai, Filipino, Japanese,
  Korean, German, French, Italian and Turkish.
- A new Keepin speaks the language of the device, English where it has none of
  its languages. One that ran before keeps its own.
- Seventeen color themes in place of five, colors of your own from a hue and a
  strength, and other colors for the dark than for the light.
- A background behind the pages: a glow, a gradient, waves, or a picture of your
  own, as opaque as you like. Another color can be mixed into the drawn ones. A
  picture is cropped on a preview of the app: drag it, make it larger, blur it,
  and turn its hue, saturation, brightness and contrast. On Android it lies
  behind the bars of the system, too, and stays put under the keyboard.
  Texts stay readable on every one.
- *Moving background*: the glow and the gradient change slowly, the waves run and
  a picture drifts. It rests while Keepin is out of sight, for who asks the system
  for less motion, and where no graphics card draws the window; on Android also
  while the phone saves its battery and while a video plays.
- How a background moves is yours to set: its speed, how far it goes, how high
  and how close together the waves are, and whether it goes on while you do
  nothing. On Android a preview shows it among the choices.
- *Glaze*: a clear look. The background shows through the cards, light
  runs along their edges, and on Android the menu bar floats over the page, which
  bends as it passes below.
- Android: with *Glaze*, each download lies on a card of its own. *Settings →
  Appearance → Download cards* sets how solid the cards are, from clear to
  solid, and shows it on your newest downloads and your background.
- Android: several links pasted or shared at once go to the queue together, in
  the default format, once you confirm.
- Android: a download moves aside under a finger: to the left to delete its
  file, which asks first, to the right to share it or to take it off the
  history.
- *Settings → Network* on every system: a proxy of your own (HTTP, HTTPS,
  SOCKS5, SOCKS4 or SOCKS4a, with a username, a password and a list of hosts
  that go without it), none, or the system's. A whole address pasted fills the
  fields. The password is kept in the system's password store, never in
  `settings.json`; where the system has none, it lasts until Keepin closes.
- *Settings → Network*: IPv4 or IPv6 only, for a network where the other is
  slow or blocked.
- *Settings → Network*: DNS over HTTPS by Cloudflare, Google, Quad9, AdGuard or
  an address of your own. If it fails, Keepin says so and does not switch to
  the system's DNS. yt-dlp cannot use it and stays with the system's DNS.
- *Test connection* tells how long a page takes by the way chosen, or in plain
  words why it does not come.
- Download only a part of a video, or of its audio: *Part of the video* below
  the formats takes a start and an end, as text (80, 1:20, 01:02:03) or with a
  slider, and tells how long the part is and about how large. A YouTube link's
  `t=`, `start=` and `end=` fill it in. Nothing is re-encoded, and the file's
  name, the queue and the history carry the times.
- Where the source allows it, only that part is downloaded. Where it does not,
  as with what yt-dlp transfers, the whole video is downloaded and then cut on
  the device; the queue says so.
- `keepin-engine download` takes `--from` and `--to`.
- Keepin for Linux, a first beta, on x64 and ARM64 with GTK 4.14 or later:
  packages for Debian and Ubuntu, Fedora, and Arch, and an archive with an
  install script for the rest. yt-dlp, FFmpeg and Deno are installed from the
  publishers' builds for Linux, with your consent, as on Windows. A new version
  is told of in the app and opened on its release page, never downloaded by
  Keepin. Pictures of videos saved without one need FFmpeg.
- `keepin-release` signs the channels `linux-stable` and `linux-beta`, whose
  version it reads from the `.deb`.

### Changed

- Keepin follows the system's proxy settings, automatic configuration (PAC)
  included, for searches, pictures, downloads, components, updates and yt-dlp.
  Until now it read only the `HTTP_PROXY` family of variables, which still come
  first.
- A proxy or a DNS over HTTPS that does not work is named as such instead of
  "The connection was lost". The queue waits, keeps what was saved, and goes on
  once it works.
- Android: while a proxy of your own or DNS over HTTPS is in use, updates are
  checked only when Keepin is open, as Android's background check cannot
  follow them.
- Only the language shown is held in memory.
- Chinese texts are drawn in Noto Sans CJK SC where Microsoft YaHei UI is not
  installed.
- Android: a file you delete goes from the history and the queue at once, where
  its row stayed and said that the file is gone.
- Android: *Search* tells of a missing link only when you press it, and only for
  a moment; the message once stayed even with a link in the field.
- Android: Keepin gives memory back after work on pictures, and draws less.

### Fixed

- A TikTok slideshow or a Douyin note was refused as a post without a video.
- Android: a post shared by TikTok Lite is found; the link to the app that comes
  with it had the whole text refused.
- Windows: the banner about a newer Keepin stays once that version is
  downloaded, says that it is ready and offers to restart; it went away without
  a word.
- Android: a newer version is looked for, and offered, as soon as *What's New*
  is closed, and not only at the next start.

## [0.5.6] - 2026-12-29

### Changed

- Android: audio is said to be saved to Music, where the phone keeps it, and no
  longer to the gallery.

### Fixed

- Android: a page, a list or a sheet no longer stays put under a finger that
  sets off a little sideways, as a thumb does in its arc.
- Android: a page, a list or a sheet flung against its end follows the next
  swipe back at once; quick swipes no longer leave it stuck there.
- Android: *Settings → Components* names all that yt-dlp is used for: also as a
  fallback for YouTube and TikTok.

## [0.5.5] - 2026-12-27

### Added

- Android: What's New opens once after an update, as on Windows, and again from
  *Settings → Updates*.

### Changed

- Android: with automatic checks on, a new version opens by itself, once, when
  Keepin is opened or comes back to the front, unless a link or a failed
  download is waiting there. Until it is installed, a line on the Download page
  leads to it. Before, a message at the bottom told of it for four seconds, and
  not again the next time Keepin was opened.
- Keepin checks for a new version each time it is opened, and hourly while it
  stays open, at least five minutes apart. Before, it checked once a day.
- Windows: an update whose download fails is tried again after about an hour,
  twice, and then at most once a day.
- Android: the check is also made on the way back to Keepin, and once a lost
  connection returns.

## [0.5.4] - 2026-12-26

### Added

- Seven more sites on Windows and Android: Threads, Pinterest, Douyin,
  Bilibili, Bstation, Shopee Video and, as an experiment, RedNote. Each is read
  from what the site shows to anyone, signed out. Bilibili gives 480p that way
  and Bstation 720p; Shopee Video and RedNote put their mark in the picture.
- A player inside Keepin. Saved videos and audio play in the preview, or over
  the whole window, with pause, position and sound. "Open in another app"
  stays.
- Many videos can be watched before they are saved, from the play button on the
  picture of a link's result. Sources that keep picture and sound apart, such
  as Bilibili, play once they are saved.
- Android: a notification when a new version is out, also while Keepin is
  closed. It follows "Check for updates automatically", and downloads nothing
  by itself.
- Android: the Download page says that a link can come from another app's Share
  button.

### Changed

- The APK is 3 MB smaller: 18.7 MB, from 21.6 MB. It carried parts of yt-dlp
  and Python that Keepin never uses.

### Fixed

- Android: the keyboard no longer covers the actions of a download.
- Android: a panel that comes up from the bottom follows the finger evenly. It
  missed about every third frame of the display.
- Android: a Facebook video could be saved in AV1 on a phone that has no AV1
  decoder, so that its gallery could not open it. Such a phone now gets H.264
  by itself, and formats that may not play everywhere say so.
- YouTube videos made for children were called unavailable. They are now
  looked up a second time in the way the bot check already used.
- Android: TikTok could not be used on a network that tikwm.com blocks, and the
  message blamed TikTok ("HTTP 403"). Keepin now asks TikTok itself then.
- An episode of TikTok's short dramas was called removed. Keepin now says that
  TikTok does not give it.
- YouTube videos of which only 360p was offered are now offered in every
  H.264 quality YouTube gives. To some connections YouTube serves the higher
  qualities as HLS playlists instead of files, and Keepin left those out. It
  now joins their segments into the MP4 itself, without re-encoding, and
  pausing or a dropped connection keeps the segments already saved.
- When YouTube asks to verify that you are not a bot, the second way through
  yt-dlp answers far more often: it now also asks YouTube's client for embedded
  videos. On Windows this needs Deno, which Keepin offers to install then. On
  Android that client was asked with data that made it fail, and tokens whose
  length needed padding were not used.
- A YouTube download that was refused, by the bot check or by the server that
  holds the video, stopped there. It now takes the second way through yt-dlp
  once, as a search does, and goes on in the quality chosen, with what was
  saved where YouTube gives the same files. With nothing saved yet, it takes
  the streams of another YouTube client than the one just refused.
- Going on with a paused download kept asking for another quality when YouTube
  served the same one in another form.
- Android: a download that failed left the Download page without a word. A
  message now says so, and leads to the queue.
- TikTok videos are offered in their HD quality. TikTok serves its 1080p, and
  often 720p too, in H.265 only, which Keepin left out, so that 540p or 720p
  was the most it offered. H.264 is still taken where both exist, and M4A and
  MP3 keep their sound from it. A PC without Microsoft's H.265 decoder is
  offered HD as well, but keeps H.264 as the one chosen by itself.
- Android: scrolling asks less of the phone's graphics. The background was drawn
  twice, and the color cards in Settings in many small steps.

## [0.5.2] - 2026-12-25

### Added

- On Windows, Keepin opens with the size and place its window had when it was
  last closed, maximized if it was, also after *Restart now* for an update. A
  window that was partly off the screen, or whose screen has changed since, is
  moved back inside it; one that no longer fits opens at its first size.

### Changed

- The README files give the current sizes of the programs and say which Android
  versions were tested.

### Removed

- The choice of update channel, *Stable* or *Beta*, in Settings, on Windows and
  Android. Versions are final ones now, and Keepin offers the next one, whatever
  was chosen before. A pre-release, should you install one, is offered newer
  pre-releases as well, up to the final version.

### Fixed

- A download moves forward on a connection that keeps dropping, as what came
  before each cut or pause is kept. On Windows it could fetch the same part
  over and over.
- When the folder or drive of a download is away for a while, what was saved
  stays, and *Try again* goes on from there.
- A finished download is no longer lost when another program, such as a virus
  scanner, holds its file for a moment. If the wait is too long, *Try again* or
  the next start of Keepin only puts it in place.
- When the format you chose is no longer offered, Keepin still asks for another
  after a restart, instead of downloading the highest video by itself.
- On Android, TikTok and Facebook videos whose sound and picture differ in
  length are saved, instead of being refused after the whole download. So are,
  on Windows too, videos from TikTok, Instagram, Facebook and X whose sound
  starts later than the picture.
- When the connection drops or a platform's server does not answer while the
  formats are read, Keepin says so instead of offering no format or only the
  sound. A download in the queue goes on by itself once the connection is back.
- When Facebook asks to sign in for a video's file, Keepin says that the video
  needs access permission.
- Settings are no longer replaced by the defaults when another program holds
  their file as Keepin starts. A damaged file is kept as
  `settings.json.damaged` before a new one is saved.
- Closing Keepin while it downloads its own update leaves no partial file
  behind. On Windows, an automatic download of an update that failed is tried
  again after about an hour, up to twice, not only the next day.
- On Windows, closing Keepin while it is minimized and downloading brings its
  window back with the question, instead of seeming to do nothing.
- On Windows, a folder Keepin cannot write to is told on the Download screen
  too, not only in Settings.
- On Windows, *Cancel* works on the first click while yt-dlp is downloaded, the
  time to the next try counts down while a download waits for the network, and
  the pictures of a queue of more than 60 videos no longer flicker.
- On Android, when downloads fail or need you while Keepin is in the background,
  one notification says so once the queue has finished, and coming back opens the
  queue.
- On Android, when finished files cannot be copied to the gallery or your folder
  while Keepin is in the background, one notification says so, and coming back
  opens the history and says it again.
- On Android, the history no longer keeps yesterday's files under *Today* when
  Keepin stays open past midnight.

## [0.5.1] - 2026-12-25

### Fixed

- On Windows, videos in the history without a picture, such as those saved
  before 0.5.0 or while the picture could not be fetched, get one made from the
  saved file. This happens on your computer, a few seconds after Keepin starts.
- `Keepin.exe` names Keepin as its maker in its properties, which was empty.

## [0.5.0] - 2026-12-24

### Added

- On Windows, the queue and the history show each video's picture. Press it
  for a large preview, and *Play* once the file is saved. The pictures are
  kept on your computer and go with their entry.
- On Windows, a layout for the queue and the history, in Settings >
  Appearance: *Calm*, *Compact* or *Gallery*.
- Four colors beside Keepin's own, on Windows and Android: *Sea*, *Forest*,
  *Dusk* and *Orchid*, each in light and dark (Settings > Appearance > Color).
- *Follow the video's picture*, on Windows and Android: the colors come from the
  picture of the video you opened or are downloading. It is off until you turn
  it on.
- The font of the app, on Windows and Android: Figtree, Nunito, Lora, Atkinson
  Hyperlegible, JetBrains Mono, Comic Neue or the device's own (Settings >
  Appearance > Font).
- On Windows, a paused download shows how far it got.
- On Windows, *Pause all*, *Continue all* and *Clear finished* for the whole
  queue.
- On Windows, a notification when the queue ends while you use another window,
  which Settings can turn off, and the progress on the taskbar button.
- Spanish, Russian, Hindi, Brazilian Portuguese and Simplified Chinese can be
  chosen as the language, on Windows and Android. The release notes in the app
  stay in Indonesian and English.

### Changed

- The language is chosen from a list that names each language in itself: in
  Settings, and on Windows also on the first start's screen.
- On Windows, a download that has not ended has *Cancel* alone, and one that has
  ended a cross that takes it off the list.

### Fixed

- On Android, the choices of a setting are as large as one another: *Audio WebM*
  no longer stands alone across a line of its own.
- On Android, the formats of a video are tiles of one size in even rows: eight
  are four and four.
- On Windows, notifications and Task Manager call the program Keepin, not
  Keepin.exe.
- A video cropped to a wide shape has the quality it is known by: 3840 x 1646 is
  2160p (4K), not 1646p, and the 1080p limit takes 1920 x 800, not 2560 x 1080.
- On Windows, the theme and update channel choices and the buttons of the
  question at closing follow a change of the language at once.

## [0.5.0-beta.4] - 2026-12-23

### Added

- A banner at the top of the Download screen on Windows when a newer Keepin
  is found: its version and size, the download's progress, *Download the
  update*, *Release notes* and *Close*. Closing it hides it until a newer
  version comes; Settings still offers the update.

### Fixed

- On Android 8 to 11, the link field follows the dark theme chosen in Keepin.
  It stayed white.
- On Android 8 and 9, the splash shows at the start, and the menu of a long
  press on the link is dark in the dark theme.
- On Android 9, recordings whose sound starts later than their picture are
  saved as MP3. They ended in an error.

## [0.5.0-beta.3] - 2026-12-23

### Changed

- On Android, the format tiles fill every row, so none ends in a gap.
- When YouTube asks to verify that you are not a bot, Keepin now reads the
  video through yt-dlp instead of stopping, without a sign-in, on Windows and
  Android. Other refusals still stop.
- The connection details on Android list the steps of that fallback and how
  each ended.
- On Android, each pre-release has a version code of its own, higher than the
  one before, as the system's installer expects of an update.

### Fixed

- Bytes already saved of a YouTube video count whichever way Keepin reads it
  when the download goes on.
- The queue is no longer saved once more in the moment after Keepin closed.

## [0.5.0-beta.2] - 2026-12-23

Second public beta for Windows, and the first for Android 8 and later (ARM64).

### Added

- Stable and Beta update channels. Keepin reads a signed manifest for each
  channel from this repository and downloads releases from its GitHub
  Releases. Pre-release builds follow Beta until you choose otherwise in
  Settings.
- What's New, shown once after Keepin is updated.
- Update history in Settings: the versions this computer has run, and the
  notes of every release.
- Keepin for Android (`cmd/keepin-mobile`): YouTube and
  Shorts, TikTok, Instagram, X and public Facebook video or audio in the
  formats Keepin saves by itself, with the video's picture, a queue with
  pause, resume and recovery, downloads that go on in the background, links
  from the Share sheet, and saving to the gallery.
- On Android, a navigation with Download, Queue, History and
  Settings; a history with pictures, search and a platform filter that stays
  on the phone, apart from the files themselves; settings for theme, language
  (Indonesian and English), first quality and format, downloads at once, a
  copy to the gallery or to a folder of your choice; and a button that clears
  the link.
- On Android, MP3, converted on the phone after the download; and
  a check for updates in Settings, with the Stable and Beta channels, that
  downloads a signed release and hands it to Android's installer. As on
  Windows, a build without update keys checks nothing.
- Project documentation for contributors: development setup, architecture,
  licensing, security policy, and issue and pull request templates.

### Changed

- Source, issues, downloads and release notes now live together at
  [fraxzu/keepin](https://github.com/fraxzu/keepin).

### Security

- yt-dlp reads only the platform of the link. A post on X without a video made
  it open the page the post links to.
- Built with Go 1.27.5, which fixes four vulnerabilities in its HTTP and JSON
  packages that Keepin's code reaches.

### Fixed

- A download whose network disappears without closing the connection stops
  as offline after 30 seconds without data, and goes on by itself when the
  connection is back. It used to stay at the same percentage.
- The speed and time left disappear when a download has received nothing for
  5 seconds. They used to stay as they were until the connection was given up.
- A connection to YouTube that died unnoticed, as when a laptop or phone
  sleeps, no longer holds a lookup for 70 seconds and ends it as offline.
- A download resumed after a restart keeps its saved bytes when reading the
  link again fails.
- A YouTube track whose address is renewed stays the chosen one, also when the
  video lists it a second time with its loudness evened.
- A video whose picture and sound both need a new address asks YouTube once
  instead of twice.
- Instagram's share links (`instagram.com/share/…`) are accepted.
- A video's picture is taken from another of the platform's addresses when
  the first one fails. On Android, TikTok's WebP pictures are read at all.
- On Android, no thin line in the link field on screens where its
  edge falls between two pixels, and the history shows the same length as the
  preview.
- `Keepin.exe` and its installer carry Keepin's icon, so Windows shows it in
  the Start menu, search and Explorer.
- The Windows icon's rounded corners are transparent instead of white.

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

[Unreleased]: https://github.com/fraxzu/keepin/compare/v0.6.0...HEAD
[0.6.0]: https://github.com/fraxzu/keepin/compare/v0.5.6...v0.6.0
[0.5.6]: https://github.com/fraxzu/keepin/compare/v0.5.5...v0.5.6
[0.5.5]: https://github.com/fraxzu/keepin/compare/v0.5.4...v0.5.5
[0.5.4]: https://github.com/fraxzu/keepin/compare/v0.5.2...v0.5.4
[0.5.2]: https://github.com/fraxzu/keepin/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/fraxzu/keepin/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/fraxzu/keepin/compare/v0.5.0-beta.4...v0.5.0
[0.5.0-beta.4]: https://github.com/fraxzu/keepin/compare/v0.5.0-beta.3...v0.5.0-beta.4
[0.5.0-beta.3]: https://github.com/fraxzu/keepin/compare/v0.5.0-beta.2...v0.5.0-beta.3
[0.5.0-beta.2]: https://github.com/fraxzu/keepin/compare/v0.5.0-beta.1...v0.5.0-beta.2
[0.5.0-beta.1]: https://github.com/fraxzu/keepin/releases/tag/v0.5.0-beta.1
