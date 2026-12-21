# Security policy

## Supported versions

Keepin Desktop is in public beta. Security fixes go into the newest
release, on both the Stable and the Beta channel. Please update before you
report a problem.

| Version | Supported |
| --- | --- |
| The newest release | Yes |
| Older releases | No; update to the newest |

## Reporting a vulnerability

**Do not open a public issue for a security problem.** Report it privately
through GitHub:
[**Report a vulnerability**](https://github.com/fraxzu/keepin/security/advisories/new)
(*Security → Advisories → Report a vulnerability*).

Please include:
- the Keepin version and your Windows version;
- what an attacker can do, and under which conditions;
- the steps or a proof of concept that shows it;
- whether the problem is already public.

Do not include other people's personal data, cookies or private media in a
report.

We aim to acknowledge a report within seven days and to keep you informed
until it is fixed. Once a fix is released, we credit you in the release
notes unless you prefer otherwise. Please give us a reasonable time to
release a fix before you disclose the problem.

## Scope

In scope:
- **Keepin Desktop itself:** the app, the installer, the portable package
  and the update mechanism.
- **How Keepin handles files.** Keepin must never delete, overwrite or trim
  a file it cannot prove it made.
- **How Keepin verifies components.** yt-dlp, FFmpeg and Deno must be
  verified before they run.
- **Personal data in Keepin's output.** No link, title, path, cookie or
  token may leak into diagnostics, logs or error messages.

Out of scope, reported to their own projects instead:
- vulnerabilities in yt-dlp, FFmpeg or Deno themselves;
- vulnerabilities in the websites Keepin downloads from;
- vulnerabilities in [MyGo](https://github.com/egoist/mygo) or other
  dependencies, unless Keepin's use of them is the cause.

## How updates are protected

- **Signed manifests.** Keepin reads a manifest for its release channel
  (Stable or Beta). Each manifest is signed with Ed25519 keys whose public
  halves are built into Keepin. A manifest is taken only if all of these
  hold:
  - enough of those keys signed exactly its bytes;
  - it has not expired;
  - it is not older than the last one taken on that channel;
  - it offers no older app than the one running.
- **Verified downloads.** The app it names is downloaded over HTTPS and
  verified by size and SHA-256 before it is used.
- **Safe swap.** A new version is tested before it replaces the running
  one. A version that does not start is taken back automatically.
- **Keys stay offline.** The private signing keys are kept offline by the
  maintainer and never enter this repository, CI or any release asset.
- **Builds without keys.** A build without public update keys never checks
  for updates.

If you find a way around any of this, please report it as described above.
