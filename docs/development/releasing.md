# Releasing

Runnir is licensed under the [Apache License 2.0](../../LICENSE) ([ADR 0008](../decisions/0008-apache-2-license.md)). The licenses of the third-party code it ships (the app's Swift packages, the Core's Go modules, ions and its modules, and Go) are in Settings › About, in `Contents/Resources/Licenses/notices.json`, printed by `runnir licenses`, and in each archive of the command-line interface (`NOTICES.txt`, `act-NOTICES.txt`) ([B49](../superpowers/specs/2026-11-06-license-notices-design.md)); `scripts/update-notices.sh` regenerates them and CI fails when they are out of date.

Releases are tag-based. Before a tag is pushed, the user documentation on the website (`www.runnir.com/docs`, repository `runnir-landing`), its changelog and [landing-status.json](../product/landing-status.json) are updated for that tag and merged (see [AGENTS.md](../../AGENTS.md)):

```bash
git tag v0.1.0
git push origin v0.1.0
```

The release workflow runs in the GitHub environment `release`, which only `v*` tags reach. It builds the app and the archives of the command-line interface ([ADR 0009](../decisions/0009-standalone-cli.md)): one folder per system and architecture with `runnir`, `ions`, the license and notices, and on macOS the Keychain helper `RunnirKeychain.app`. Only then does it sign, with Developer ID, the hardened runtime and a secure timestamp: Runnir.app (with `runnir-core` and `act` inside, and the Developer ID provisioning profile of `com.runnir.app`), and in the two macOS folders `runnir`, `act` and the helper (with the profile of `com.runnir.cli` and the shared Keychain group). Apple notarizes the app and both folders in one submission; the app's and the helpers' tickets are stapled. It attaches `Runnir-<tag>.zip`, `Runnir-<tag>.dmg`, the six `runnir-cli-<version>-<os>-<arch>.tar.gz` (`.zip` for Windows; `<version>` is the tag without its `v`) and `runnir-cli-<version>-checksums.txt` to a draft release; after it uploads them it downloads them back and checks their SHA-256 against the built files. A tag fails, naming what is missing, when one of the secrets `DEVELOPER_ID_P12`, `DEVELOPER_ID_P12_PASSWORD`, `DEVELOPER_ID_PROFILE`, `DEVELOPER_ID_CLI_PROFILE`, `NOTARY_KEY_P8`, `NOTARY_KEY_ID`, `NOTARY_ISSUER_ID` or the variable `APPLE_TEAM_ID` is not set, or when a profile does not list the certificate of the .p12. The Linux and Windows archives are not signed. The archives' signing and notarization have not yet run in a tag. Release assets are the only build output CI keeps: pull request and `main` runs build and check the app and Core but upload no Actions artifacts, and no workflow saves Actions caches. The notes of the GitHub release are a fixed text about signing; what changed for users is in the website changelog. Updates by a click have not yet been tried from one signed tag to the next.

`DEVELOPER_ID_CLI_PROFILE` is the Developer ID provisioning profile of `com.runnir.cli`, in base64. Add it from the profile file without pasting it anywhere:

```bash
base64 -i ~/.config/runnir/cli-release.provisionprofile | gh secret set DEVELOPER_ID_CLI_PROFILE --env release --repo dil-eight/runnir
```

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

An archive of the command-line interface is built locally in the same two steps; the helper needs the build's profile in `~/.config/runnir/` (`cli-release.provisionprofile`, `cli-local.provisionprofile`, `cli-dev.provisionprofile`) and the signing identity. The helper answers only a `runnir` signed by its own team, so `runnir` is signed before packing:

```bash
scripts/build-keychain-helper.sh dev build/helper
folder=$(scripts/stage-cli.sh 0.0.0-test dev darwin arm64 build/cli build/helper/RunnirKeychain.app)
scripts/sign-binary.sh "$folder/runnir" com.runnir.cli
scripts/pack-cli.sh "$folder"
scripts/check-cli-archive.sh build/cli/runnir-cli-0.0.0-test-darwin-arm64.tar.gz
```

Once a release is published, the Homebrew cask in [dil-eight/homebrew-tap](https://github.com/dil-eight/homebrew-tap) follows it by itself: its `update-cask.yml` workflow runs every hour and opens the new version, and the tap's tests install it and check its signature and notarization. The formula `runnir-cli`, which installs the archives of the command-line interface, is added to the tap after the first tag that publishes them; from then on the same workflow updates its version and checksums.
