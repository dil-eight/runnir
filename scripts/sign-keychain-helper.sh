#!/bin/sh
set -eu

# Signs a built RunnirKeychain.app (ADR 0009): embeds the build's Developer
# ID profile and signs with the hardened runtime and the entitlements the
# profile authorizes: the helper's application identifier and the shared
# group <team>.com.runnir.shared (.dev, .local). The team comes from the
# profile, never from the repository.
# Usage: scripts/sign-keychain-helper.sh APP release|local|dev PROFILE IDENTITY
if [ $# -ne 4 ]; then
    echo "usage: $0 APP release|local|dev PROFILE IDENTITY" >&2
    exit 2
fi
app=$1 build=$2 profile=$3 identity=$4
here=$(cd "$(dirname "$0")" && pwd)
case $build in
    release) suffix= ;;
    local) suffix=.local ;;
    dev) suffix=.dev ;;
    *) echo "unknown build $build" >&2; exit 2 ;;
esac
if [ ! -f "$app/Contents/Info.plist" ]; then
    echo "$app is not an app bundle" >&2
    exit 1
fi
bundle=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")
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
