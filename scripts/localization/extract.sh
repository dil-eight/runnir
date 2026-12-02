#!/bin/sh
set -eu

# Merges the strings the last build of the Runnir target found in the code
# into the String Catalog, as Xcode does in the IDE. xcodebuild alone leaves
# the catalog untouched. Build first:
#   xcodebuild -project apps/macos/Runnir.xcodeproj -scheme Runnir \
#     -destination platform=macOS -derivedDataPath build/derived-l10n build
# A key the code no longer uses is marked stale or dropped when it has no
# translation.

cd "$(dirname "$0")/../.."
derived="${1:-build/derived-l10n}"
data="$derived/Build/Intermediates.noindex/Runnir.build/Debug/Runnir.build/Objects-normal/arm64"
[ -d "$data" ] || { echo "no build in $derived: build the Runnir scheme first" >&2; exit 1; }
xcrun xcstringstool sync apps/macos/Runnir/Resources/Localizable.xcstrings --stringsdata "$data"/*.stringsdata
