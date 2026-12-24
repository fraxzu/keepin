# What the licenses cover

Keepin's original source, tests, build scripts and documentation are
offered under **MIT OR GPL-3.0-only**. Choose either the [MIT
license](../LICENSE-MIT) or [GNU GPL version 3](../LICENSE-GPL) for that
work. Keep the copyright and license files with redistributions. The
repository uses the same choice for contributions. There is no grant of
rights to third-party media through a link or screenshot.

## Files with their own terms

| Material | Where to check |
| --- | --- |
| Go runtime and linked libraries | [Third-party notices](../THIRD_PARTY_NOTICES.md) list versions, uses and license texts. The modules retain their own terms under either choice for Keepin. |
| Figtree fonts | [SIL OFL 1.1](../internal/ui/fonts/OFL.txt). Keep the notice with the embedded fonts. |
| Nunito, Lora, Atkinson Hyperlegible Next, JetBrains Mono and Comic Neue | SIL OFL 1.1, the `OFL.txt` beside each in [internal/ui/fonts](../internal/ui/fonts). The files are as `google/fonts` publishes them. Lora has a Reserved Font Name: do not subset or change it. |
| Keepin mark, icons and README images | The mark uses the geometry in [icons.go](../internal/ui/icons.go). The [offscreen tests](../internal/ui/updates_test.go) render sample screens with placeholder artwork. |
| Historical test reports | Public media titles and pixelated previews identify test inputs. Third-party rights remain with their respective holders. |
| MP4 and M4A fixtures | [Synthetic test patterns and tone](../internal/media/mp4mux/testdata/README.md). |
| Publisher verification data | The yt-dlp public key, detached signature and publisher checksum files in `internal/components` serve as verification inputs. Preserve their origin and bytes. |
| Setup program | Inno Setup's own license is included in the notices. |
| yt-dlp, FFmpeg and Deno | Optional downloads from the publishers. Keepin for Windows ships no copies of these programs. The Android APK carries Python, OpenSSL, yt-dlp, yt-dlp-ejs, certifi, QuickJS-NG and LAME, unmodified. LAME is under the LGPL: this repository holds everything needed to build the app with another LAME. See the component table in the notices for the exact builds. |

## Check a distribution

1. Compare `go version -m dist\Keepin.exe` and `go version -m dist\keepin-engine.exe`
   with the dependency table. Review new versions, embedded files, licenses
   and notices before shipping.
2. Check the portable archive and the installed directory for both license
   files and `THIRD_PARTY_NOTICES.md`.
3. Preserve the exact source revision, build instructions and dependency
   versions for each release. When distributing under GPLv3, review sections
   4 through 6 of [the license](../LICENSE-GPL) for notices and corresponding source.
4. Keep test data and release packages separate. Only include assets whose
   origin and redistribution terms have been checked.
