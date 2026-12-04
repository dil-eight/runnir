# Releasing

Runnir is licensed under the [Apache License 2.0](../../LICENSE) ([ADR 0008](../decisions/0008-apache-2-license.md)). The licenses of the third-party code it ships (the app's Swift packages, the Core's Go modules, act and its modules, and Go) are in Settings › About, in `Contents/Resources/Licenses/notices.json`, printed by `runnir licenses`, and published with each release ([B49](../superpowers/specs/2026-11-06-license-notices-design.md)); `scripts/update-notices.sh` regenerates them and CI fails when they are out of date.

Releases are tag-based. Before a tag is pushed, the user documentation on the website (`www.runnir.com/docs`, repository `runnir-landing`), its changelog and [landing-status.json](../product/landing-status.json) are updated for that tag and merged (see [AGENTS.md](../../AGENTS.md)):

```bash
git tag v0.1.0
git push origin v0.1.0
```

The release workflow runs in the GitHub environment `release`, which only `v*` tags reach. It builds the app and the Core binaries, signs Runnir.app (with `runnir-core` and `act` inside, and the Developer ID provisioning profile of `com.runnir.app`) and the macOS Core binaries with Developer ID, the hardened runtime and a secure timestamp, has Apple notarize them, staples the app and attaches `Runnir-<tag>.zip`, `Runnir-<tag>.dmg` and the binaries to a draft release; after it uploads them it downloads them back and checks their SHA-256 against the built files. A tag fails, naming what is missing, when one of the secrets `DEVELOPER_ID_P12`, `DEVELOPER_ID_P12_PASSWORD`, `DEVELOPER_ID_PROFILE`, `NOTARY_KEY_P8`, `NOTARY_KEY_ID`, `NOTARY_ISSUER_ID` or the variable `APPLE_TEAM_ID` is not set. The Linux and Windows binaries are not signed. Release assets are the only build output CI keeps: pull request and `main` runs build and check the app and Core but upload no Actions artifacts, and no workflow saves Actions caches. The notes of the GitHub release are a fixed text about signing; what changed for users is in the website changelog. Updates by a click have not yet been tried from one signed tag to the next.

The same scripts sign and notarize a local archive, with the Developer ID certificate in the login keychain, a `notarytool` keychain profile (`xcrun notarytool store-credentials`) and the app's Developer ID provisioning profile from developer.apple.com in `~/.config/runnir/` (`release.provisionprofile` for `com.runnir.app`, `local.provisionprofile` for `com.runnir.app.local`, `dev.provisionprofile` for `com.runnir.app.dev`; never in the repository). Archive it as a local build: Runnir Local (`com.runnir.app.local`) is an app of its own with a pink LOCAL mark and its own data and sign-in, so it is never taken for a tagged build and never touches an installed Runnir. The team ID comes from the environment and is never written into the repository:

```bash
xcodebuild archive -project apps/macos/Runnir.xcodeproj -scheme Runnir -destination 'generic/platform=macOS' -archivePath "$PWD/build/Runnir.xcarchive" RUNNIR_BUILD=local CODE_SIGNING_ALLOWED=NO
export APPLE_TEAM_ID=<team ID> NOTARY_PROFILE=<profile> APP=build/Runnir.xcarchive/Products/Applications/Runnir.app
scripts/sign-app.sh "$APP"
ditto -c -k --keepParent "$APP" build/Runnir-notarize.zip
scripts/notarize.sh build/Runnir-notarize.zip
scripts/staple-app.sh "$APP"
```

With several valid Developer ID identities of the team, set `SIGNING_IDENTITY` to the SHA-1 of the one to use. `scripts/test-signing.sh` checks the scripts' refusals.

Once a release is published, the Homebrew cask in [dil-eight/homebrew-tap](https://github.com/dil-eight/homebrew-tap) follows it by itself: its `update-cask.yml` workflow runs every hour and opens the new version, and the tap's tests install it and check its signature and notarization.
