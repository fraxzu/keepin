# Signed update manifests

After a release is available, the maintainer publishes a signed
`stable.json` or `beta.json` here. Stable accepts final versions. Beta
accepts pre-releases and final versions. Each channel has an independent
serial number and expiration date.

An installed final version reads Stable, and a pre-release reads Beta. Up to
0.5.1 the user could choose, so installed copies set to Beta still read that
one: publish every final version on both.

Keepin for Android reads `android-stable.json` and `android-beta.json`,
which name an APK. Neither product takes the other's manifest.

All four channels have manifests: Beta since 0.5.0-beta.2, Stable since
0.5.0. The original 0.5.0-beta.1 packages have no embedded update
keys and require a manual upgrade.
Use the [release guide](../docs/RELEASING.md) for signing and verification.
Never commit private keys or test manifests.
