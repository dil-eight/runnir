#!/bin/sh
set -eu

# Builds RunnirKeychain.app, the CLI's Keychain helper (ADR 0009): the
# Swift package in apps/macos/RunnirKeychain, its Info.plist with the
# build's bundle identifier, the build's Developer ID profile, and a
# signature with the hardened runtime and the entitlements the profile
# authorizes: the helper's application identifier and the shared group
# <team>.com.runnir.shared (.dev, .local). The team comes from the
# profile, never from the repository.
# Usage: scripts/build-keychain-helper.sh release|local|dev OUT_DIR
if [ $# -ne 2 ]; then
    echo "usage: $0 release|local|dev OUT_DIR" >&2
    exit 2
fi
build=$1 out=$2
here=$(cd "$(dirname "$0")" && pwd)
case $build in
    release) bundle=com.runnir.cli suffix= ;;
    local) bundle=com.runnir.cli.local suffix=.local ;;
    dev) bundle=com.runnir.cli.dev suffix=.dev ;;
    *) echo "unknown build $build" >&2; exit 2 ;;
esac
identity=${RUNNIR_SIGNING_IDENTITY:-}
if [ -z "$identity" ] && [ -f "$HOME/.config/runnir/dev-signing-identity" ]; then
    identity=$(sed -n 1p "$HOME/.config/runnir/dev-signing-identity" | tr -d '[:space:]')
fi
profile=${RUNNIR_CLI_PROFILE:-$HOME/.config/runnir/cli-$build.provisionprofile}
if [ -z "$identity" ] || [ ! -f "$profile" ]; then
    echo "the helper needs a signing identity and the profile $profile" >&2
    exit 1
fi
package=$here/../apps/macos/RunnirKeychain
swift build --package-path "$package" -c release --arch arm64 --arch x86_64 >&2
binary=$(swift build --package-path "$package" -c release --arch arm64 --arch x86_64 --show-bin-path)/RunnirKeychain
app=$out/RunnirKeychain.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp "$binary" "$app/Contents/MacOS/RunnirKeychain"
cp "$package/Info.plist" "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle" "$app/Contents/Info.plist"
application=$("$here/check-profile.sh" "$profile" "$bundle" "$identity")
team=${application%%.*}
cp "$profile" "$app/Contents/embedded.provisionprofile"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
entitlements=$work/entitlements.plist
/usr/libexec/PlistBuddy -c "Add :com.apple.application-identifier string $application" "$entitlements" >/dev/null
/usr/libexec/PlistBuddy -c "Add :com.apple.developer.team-identifier string $team" "$entitlements" >/dev/null
/usr/libexec/PlistBuddy -c "Add :keychain-access-groups array" "$entitlements" >/dev/null
/usr/libexec/PlistBuddy -c "Add :keychain-access-groups:0 string $team.com.runnir.shared$suffix" "$entitlements" >/dev/null
timestamp=--timestamp
if [ "$build" = dev ]; then timestamp=--timestamp=none; fi
codesign --force $timestamp --options runtime --sign "$identity" --entitlements "$entitlements" "$app"
echo "$app"
