# First beta migration checklist

**Pending owner approval.** The [original pre-release](https://github.com/fraxzu/keepin-releases/releases/tag/v0.5.0-beta.1)
stays available throughout. Keep the old repository and its downloads
intact. The original packages do not read an update channel.

## Verified source

- [Installer](https://github.com/fraxzu/keepin-releases/releases/download/v0.5.0-beta.1/Keepin-Setup-0.5.0-beta.1.exe)
- [Portable ZIP](https://github.com/fraxzu/keepin-releases/releases/download/v0.5.0-beta.1/Keepin-0.5.0-beta.1-portable.zip)
- [Checksums](https://github.com/fraxzu/keepin-releases/releases/download/v0.5.0-beta.1/SHA256SUMS)

On 21 December 2026 the five assets below downloaded without credentials.
Their SHA-256 values matched the GitHub asset digests. Both package
hashes also matched the published `SHA256SUMS`. The portable app reports
`vcs.modified=false` and revision
`afff8e6eff3ef167570761781e3f6055c609e7b0` in `go version -m`.

| File | Bytes | SHA-256 |
| --- | ---: | --- |
| Keepin-Setup-0.5.0-beta.1.exe | 8078295 | `3deffdaff98391a0c2ff8c07e2cbfa99521673583982ab330ac50ef6991cd25c` |
| Keepin-0.5.0-beta.1-portable.zip | 8244630 | `7ffed93f5974236aa5068c3a03f44efa3c3b74f948c01d53652489e1766673ba` |
| INSTALL.md | 3646 | `176b24ef54d0389347f9ba8141469f681c2cca8d424fefd5be39aaf2d94bb7a5` |
| KNOWN-ISSUES.md | 2496 | `70e17c3005c9ccdbeeae76e35e99bd2da2de16ef8bc2dc4df1aee94b10c2fee2` |
| SHA256SUMS | 195 | `a4d83f327a05811691e42455cff7d8cea19ce95bc2a22573f8a3775513eac069` |

## After the publication review

1. Resolve the private audit findings, obtain approval and confirm the
   main repository is publicly readable. Recheck the source release
   title, body, tag, pre-release flag and all five hashes. Stop on any
   discrepancy. Preserve links in the original release notes.
2. Confirm the exact embedded revision above is available in the main
   repository. If the tag already exists, verify its target. Stop if it
   differs or if history cleanup changed the build commit. Create
   `v0.5.0-beta.1` only at the verified revision.
3. Draft a **pre-release** in `fraxzu/keepin`. Copy the original title and
   Markdown body verbatim. Attach the five original files byte for byte.
   Do not rebuild, repackage or add a raw executable, test key or manifest.
4. Verify the draft and publish only with release approval. Check the tag,
   title, body and pre-release flag again. Download each asset from both
   repositories in a signed-out session. Compare all ten downloads with
   the table. Check redirects and the release pages as well.
5. Once verified, link the package names and changelog directly to the
   mirrored assets and tag in the main repository. Keep the original links active. In
   `fraxzu/keepin-releases`, update **only** the README with this notice.

   > Keepin Desktop has moved to [fraxzu/keepin](https://github.com/fraxzu/keepin).
   > Get [current releases](https://github.com/fraxzu/keepin/releases) there.
   > Existing downloads in this repository remain available for compatibility.

6. If a new link fails, retain or restore the old links and investigate.
   Never replace an existing tag or remove legacy assets as a fallback.
   Follow the [release guide](RELEASING.md) for future versions.
