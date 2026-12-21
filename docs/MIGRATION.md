# First beta migration record

[Keepin Desktop 0.5.0-beta.1](https://github.com/fraxzu/keepin/releases/tag/v0.5.0-beta.1) is available from the main repository. The original pre-release remains available for compatibility. These packages require manual upgrades.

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

## Verification on 21 December 2026

The tag in the main repository points to the clean build revision above.
The release title, Markdown notes and pre-release flag match the original.
All five assets downloaded without authentication from both repositories.
Each pair matched byte for byte and passed the recorded SHA-256 checks.

Use [fraxzu/keepin](https://github.com/fraxzu/keepin) for development,
issues, future releases and update manifests. Keep all original download
links active. See [Releasing Keepin Desktop](RELEASING.md) for future builds.
