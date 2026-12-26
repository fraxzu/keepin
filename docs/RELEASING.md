# Releasing Keepin

Use [fraxzu/keepin](https://github.com/fraxzu/keepin) for source, release
assets and signed update manifests. The [first beta migration](MIGRATION.md)
preserves an existing build and has a separate procedure. This guide is for
future releases after owner approval.

## Prepare the signing keys

Only the owner creates production keys. Run the release tool on a trusted
machine and write to encrypted offline storage outside the checkout.

```powershell
go run .\cmd\keepin-release keygen -out E:\keepin-keys
```

Back up the private `.pem` offline. Only the base64 text in the `.pub`
file belongs in a build. Keep private material out of Git, CI, support
logs and release assets. A build can trust several distinct keys. Set
`-UpdateThreshold` to the required number of signatures and provide that
many distinct signing keys when releasing. Plan rotation while the old
build's threshold can still be met. Loss of signing access requires a
manual upgrade.

## Build from a clean revision

Update the changelog and the Indonesian and English release notes together.
Run the [development checks](DEVELOPMENT.md) and review the [licenses](LICENSING.md).
The following example uses one public key and a future pre-release.
Replace the version, file version and key ID for the approved release.

```powershell
$version = '0.6.0-beta.1'
$channel = 'beta'
$pub = (Get-Content -Raw 'E:\keepin-keys\keepin-update-<id>.pub').Trim()
.\scripts\build.ps1 -Version $version -UpdateKeys $pub -UpdateThreshold 1
ISCC.exe "/DAppVersion=$version" /DFileVersion=0.6.0.1 installer\keepin.iss
Compress-Archive -Path dist\Keepin.exe, LICENSE-MIT, LICENSE-GPL, THIRD_PARTY_NOTICES.md -DestinationPath "dist\Keepin-$version-portable.zip" -CompressionLevel Optimal
go version -m dist\Keepin.exe
```

Verify the embedded revision and `vcs.modified=false`. The release tag must
point to that exact commit. A build without public keys never checks for
updates. The default manifest URL is
`https://raw.githubusercontent.com/fraxzu/keepin/main/updates/{channel}.json`.
Use an HTTPS URL with the literal `{channel}` placeholder for a custom server.

Authenticode signing is optional. The build script accepts a trusted
`-SignCommand` with a quoted `"{file}"` placeholder. Inno Setup has a separate
signing hook. Sign before computing any checksums. Describe unsigned packages
clearly and keep Windows protection enabled.

## Sign and verify each channel

Stable accepts final versions only; Beta accepts both. Offer every final
version on both channels of both apps, four manifests: `stable`, `beta`,
`android-stable` and `android-beta`. An installed final version reads the
Stable manifest and a pre-release the Beta one; there is no choice in the app.
Versions up to 0.5.1 had one, and those set to Beta, like installed
pre-releases, read the Beta manifest alone and stay behind without it. A
pre-release goes on the Beta channels only. Renew each manifest before its
default 90-day expiration, even when the application version stays the same.
Increase the serial independently per channel. The default is Unix time
in seconds. Use `-serial` when needed. The signing tool refuses to overwrite
an existing file.

```powershell
$repo = 'https://github.com/fraxzu/keepin'
$target = "dist\$channel.json"
.\dist\keepin-release.exe sign -channel $channel -key 'E:\keepin-keys\keepin-update-<id>.pem' -app dist\Keepin.exe -version $version -url "$repo/releases/download/v$version/Keepin.exe" -notes "$repo/releases/tag/v$version" -out $target
.\dist\keepin-release.exe verify -channel $channel -manifest $target -keys $pub -threshold 1 -app dist\Keepin.exe
```

Stop on any command failure. Sign the standalone app that answers
`-keepin-probe` with the declared version. The client needs those exact
bytes. Never point the manifest at an installer or ZIP.

## Android

The APK follows channels of its own, `android-stable` and `android-beta`,
signed with the same update keys. Raise `version` and `android.versionCode` in
`mygo.json`, fetch what the APK carries, and pass the public key to the build.
The code is two digits each for minor, patch and pre-release after the major,
the final release being 99: 0.5.0-beta.3 is 50003 and 0.5.0 is 50099. A test
holds the two together.

```powershell
go run ./cmd/keepin-mobile/fetch
$env:MYGO_LDFLAGS = "-X main.updateKeys=$pub -X main.updateThreshold=1"
mygo build -platform android/arm64
.\dist\keepin-release.exe sign -channel android-beta -key 'E:\keepin-keys\keepin-update-<id>.pem' -app dist\keepin-$version.apk -version $version -url "$repo/releases/download/v$version/keepin-$version.apk" -out dist\android-beta.json
```

Without `android.keystore` in `mygo.json`, `mygo build` signs with the debug
key. Replace that signature before `sign`, so that the build stays one of an
unmodified checkout. The release key is the owner's, outside the repository:

```powershell
apksigner sign --ks E:\keepin-keys\keepin-android.keystore --ks-key-alias keepin --ks-pass env:KEEPIN_KEYSTORE_PASSWORD --out dist\keepin-$version.apk dist\android\keepin-$version.apk
apksigner verify --print-certs dist\keepin-$version.apk
```

`sign` reads the version from the APK with the SDK's `aapt2`. Android
installs an update only over an app signed with the same key, so a phone with
a debug-signed preview has to remove it, and the downloads in it, before the
first release. Losing the release key ends updates for every installed app.

## Publish in order

1. Test the installer, portable archive, update on close, rollback and
   removal with isolated profiles. The scripts under `docs/phase5/scripts`
   use **test builds only**. For simulations sign the pre-release fixture
   with `-channel beta` as `manifest-beta.json` and use a fresh work directory.
2. After approval, publish the app, installer, portable ZIP, checksums,
   release notes and known issues. List sizes, SHA-256 hashes, Windows
   requirements, the data folder and optional components. Mark a pre-release
   accordingly, and a final version as the latest release.
3. Download all assets without authentication and verify their bytes.
   Verify the signed manifest against the downloaded app.
4. Publish the verified manifest unchanged in [updates/](../updates/) on
   `main` last. Fetch the raw file anonymously and verify again. Record the
   expiration date and schedule renewal with the owner.

## Installation and recovery

Setup installs per user in `%LOCALAPPDATA%\Programs\Keepin`. Both packages
use `%LOCALAPPDATA%\Keepin` for data. Setup asks a running Keepin to close
and stops if the user still needs to respond.

Keepin checks each time it is opened and hourly while it stays open, at
least five minutes apart. A failed download is tried again after an hour,
twice, and then at most once a day. Up to 0.5.4 Keepin checked once a day,
so those versions can find a release a day late. Users can turn off
automatic checks or check manually. When closing with a finished queue,
Keepin rechecks the signed offer, checks the downloaded app and probes its
version before swapping files. It skips the swap at sign-out and shutdown.
The previous executable remains as `Keepin.exe.prev`. After two failed
starts Keepin restores that copy and refuses the failed download.

Uninstall keeps data by default. Explicit removal uses
`-keepin-remove-data` for managed state, verified temporary files, ledger
entries and matching components. Silent removal requires
`/KeepinRemoveData=yes`. Use `/KeepinData=<folder>` only with an isolated
test profile. Close Keepin before uninstalling.
