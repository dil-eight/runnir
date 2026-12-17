#!/bin/sh
set -eu

# Checks a CLI archive from pack-cli.sh: one top folder named as the
# archive, holding exactly runnir, ions, LICENSE.txt, NOTICES.txt,
# ions-NOTICES.txt and on macOS RunnirKeychain.app with its profile.
# --signed (macOS only, APPLE_TEAM_ID set) also checks the signatures of
# runnir, ions and the helper and the helper's stapled ticket.
# Usage: scripts/check-cli-archive.sh [--signed] ARCHIVE
signed=no
if [ "${1:-}" = --signed ]; then
    signed=yes
    shift
fi
if [ $# -ne 1 ] || [ ! -f "$1" ]; then
    echo "usage: $0 [--signed] ARCHIVE" >&2
    exit 2
fi
archive=$1
here=$(cd "$(dirname "$0")" && pwd)
file=$(basename "$archive")
case $file in
    runnir-cli-*-windows-*.zip) name=${file%.zip} exe=.exe ;;
    runnir-cli-*.tar.gz) name=${file%.tar.gz} exe= ;;
    *) echo "$file is not named as a CLI archive" >&2; exit 1 ;;
esac
case $name in
    *-darwin-*) system=darwin ;;
    *-linux-*) system=linux ;;
    *-windows-*) system=windows ;;
    *) echo "$file names no system" >&2; exit 1 ;;
esac
if [ "$signed" = yes ] && [ "$system" != darwin ]; then
    echo "--signed is only for macOS archives" >&2
    exit 2
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
if [ -n "$exe" ]; then
    unzip -Z1 "$archive" > "$work/list"
else
    tar -tzf "$archive" > "$work/list"
fi

failed=0
# Every entry lies in the top folder.
if grep -v -e "^$name/" -e "^$name\$" "$work/list" > "$work/outside"; then
    echo "$file: entries outside $name/:" >&2
    sed 's/^/  /' "$work/outside" >&2
    failed=1
fi
expected="runnir$exe ions$exe LICENSE.txt NOTICES.txt ions-NOTICES.txt"
if [ "$system" = darwin ]; then expected="$expected RunnirKeychain.app"; fi
# The top folder holds exactly the expected entries.
sed -n "s#^$name/\([^/][^/]*\)/*.*#\1#p" "$work/list" | sort -u > "$work/top"
printf '%s\n' $expected | sort > "$work/expected"
if ! cmp -s "$work/top" "$work/expected"; then
    echo "$file: the top folder differs from what it should hold (< found, > expected):" >&2
    diff "$work/top" "$work/expected" | grep '^[<>]' >&2 || true
    failed=1
fi
required="runnir$exe ions$exe LICENSE.txt NOTICES.txt ions-NOTICES.txt"
if [ "$system" = darwin ]; then
    required="$required RunnirKeychain.app/Contents/MacOS/RunnirKeychain RunnirKeychain.app/Contents/Info.plist RunnirKeychain.app/Contents/embedded.provisionprofile"
fi
for path in $required; do
    if grep -qx "$name/$path" "$work/list"; then
        echo "$file: $path"
    else
        echo "$file: missing $path" >&2
        failed=1
    fi
done
if [ "$failed" -ne 0 ]; then
    exit 1
fi

if [ "$signed" = yes ]; then
    tar -xzf "$archive" -C "$work"
    folder=$work/$name
    "$here/check-signature.sh" "$folder/runnir" "$folder/ions" "$folder/RunnirKeychain.app"
    xcrun stapler validate "$folder/RunnirKeychain.app"
fi
