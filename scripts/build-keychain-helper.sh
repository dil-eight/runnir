#!/bin/sh
set -eu

# Builds RunnirKeychain.app, the CLI's Keychain helper (ADR 0009): the
# Swift package in apps/macos/RunnirKeychain and its Info.plist with the
# build's bundle identifier, then signs it with sign-keychain-helper.sh.
# --unsigned stops before the signature and needs no identity or profile:
# the release workflow builds everything before its signing keychain exists.
# Usage: scripts/build-keychain-helper.sh release|local|dev OUT_DIR [--unsigned]
if [ $# -lt 2 ] || [ $# -gt 3 ] || { [ $# -eq 3 ] && [ "$3" != --unsigned ]; }; then
    echo "usage: $0 release|local|dev OUT_DIR [--unsigned]" >&2
    exit 2
fi
build=$1 out=$2 unsigned=no
[ $# -eq 3 ] && unsigned=yes
here=$(cd "$(dirname "$0")" && pwd)
case $build in
    release) bundle=com.runnir.cli ;;
    local) bundle=com.runnir.cli.local ;;
    dev) bundle=com.runnir.cli.dev ;;
    *) echo "unknown build $build" >&2; exit 2 ;;
esac
if [ "$unsigned" = no ]; then
    identity=${RUNNIR_SIGNING_IDENTITY:-}
    if [ -z "$identity" ] && [ -f "$HOME/.config/runnir/dev-signing-identity" ]; then
        identity=$(sed -n 1p "$HOME/.config/runnir/dev-signing-identity" | tr -d '[:space:]')
    fi
    profile=${RUNNIR_CLI_PROFILE:-$HOME/.config/runnir/cli-$build.provisionprofile}
    if [ -z "$identity" ] || [ ! -f "$profile" ]; then
        echo "the helper needs a signing identity and the profile $profile" >&2
        exit 1
    fi
fi
package=$here/../apps/macos/RunnirKeychain
swift build --package-path "$package" -c release --arch arm64 --arch x86_64 >&2
binary=$(swift build --package-path "$package" -c release --arch arm64 --arch x86_64 --show-bin-path)/RunnirKeychain
mkdir -p "$out"
app=$(cd "$out" && pwd)/RunnirKeychain.app
rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp "$binary" "$app/Contents/MacOS/RunnirKeychain"
cp "$package/Info.plist" "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle" "$app/Contents/Info.plist"
if [ "$unsigned" = no ]; then
    "$here/sign-keychain-helper.sh" "$app" "$build" "$profile" "$identity"
fi
echo "$app"
