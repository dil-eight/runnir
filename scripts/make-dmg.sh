#!/bin/sh
set -eu

# Packs a notarized, stapled Runnir.app into a disk image with a shortcut to
# /Applications, signs it with Developer ID, notarizes it, staples the ticket
# and checks that Gatekeeper accepts it (the download for people; the app's
# own updates use the zip). Credentials as in sign-binary.sh and notarize.sh.
# Usage: scripts/make-dmg.sh APP OUTPUT.dmg
if [ $# -ne 2 ]; then
    echo "usage: $0 APP OUTPUT.dmg" >&2
    exit 2
fi
app=$1
out=$2
if [ ! -f "$app/Contents/Info.plist" ]; then
    echo "$app is not an app bundle" >&2
    exit 1
fi
case $out in
    *.dmg) ;;
    *)
        echo "$out is not a .dmg path" >&2
        exit 1
        ;;
esac
here=$(dirname "$0")
identity=$("$here/signing-identity.sh")

staging=$(mktemp -d)
trap 'rm -rf "$staging"' EXIT
ditto "$app" "$staging/$(basename "$app")"
ln -s /Applications "$staging/Applications"
rm -f "$out"
hdiutil create -quiet -volname Runnir -srcfolder "$staging" -fs HFS+ -format UDZO "$out"
codesign --force --timestamp --sign "$identity" "$out"
codesign --verify --strict "$out"
"$here/notarize.sh" "$out"
xcrun stapler staple "$out"
xcrun stapler validate "$out"
# spctl writes its verdict to standard error.
if ! assessment=$(spctl --assess --type open --context context:primary-signature --verbose=2 "$out" 2>&1); then
    echo "$assessment" >&2
    exit 1
fi
echo "$assessment"
case $assessment in
    *"source=Notarized Developer ID"*) ;;
    *)
        echo "$out is not accepted as notarized Developer ID software" >&2
        exit 1
        ;;
esac
