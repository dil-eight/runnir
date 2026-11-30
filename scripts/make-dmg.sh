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

work=$(mktemp -d)
staging="$work/staging"
volume=/Volumes/Runnir
mounted=0
cleanup() {
    if [ "$mounted" = 1 ]; then hdiutil detach -quiet -force "$volume" 2>/dev/null || true; fi
    rm -rf "$work"
}
trap cleanup EXIT
if [ -e "$volume" ]; then
    echo "$volume is already mounted: eject it first" >&2
    exit 1
fi
mkdir -p "$staging/.background"
ditto "$app" "$staging/$(basename "$app")"
ln -s /Applications "$staging/Applications"
swift "$here/make-dmg-background.swift" "$staging/.background/background.png"
hdiutil create -quiet -volname Runnir -srcfolder "$staging" -fs HFS+ -format UDRW "$work/Runnir-rw.dmg"

# The window: size, icon size, positions and the background, kept by Finder in
# the image's .DS_Store. A Mac without a Finder session cannot lay it out; the
# image is then plain but valid, and the step says so.
hdiutil attach -quiet -noverify -noautoopen -readwrite "$work/Runnir-rw.dmg"
mounted=1
if ! osascript <<APPLESCRIPT
tell application "Finder"
    tell disk "Runnir"
        open
        set current view of container window to icon view
        set toolbar visible of container window to false
        set statusbar visible of container window to false
        set the bounds of container window to {200, 120, 860, 542}
        set viewOptions to the icon view options of container window
        set arrangement of viewOptions to not arranged
        set icon size of viewOptions to 128
        set text size of viewOptions to 13
        set background picture of viewOptions to file ".background:background.png"
        set position of item "$(basename "$app")" of container window to {170, 190}
        set position of item "Applications" of container window to {490, 190}
        close
        open
        update without registering applications
        delay 2
        close
    end tell
end tell
APPLESCRIPT
then
    echo "::warning::Finder could not lay out the disk image window; the image is plain" >&2
fi
chflags hidden "$volume/.background" 2>/dev/null || true
sync
tries=0
until hdiutil detach -quiet "$volume" 2>/dev/null; do
    tries=$((tries + 1))
    if [ "$tries" -ge 10 ]; then hdiutil detach -quiet -force "$volume"; break; fi
    sleep 2
done
mounted=0
rm -f "$out"
hdiutil convert -quiet "$work/Runnir-rw.dmg" -format UDZO -o "$out"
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
