#!/bin/sh
set -eu

# Archives a folder from stage-cli.sh beside it, with the folder as the
# archive's only top entry: .zip for Windows, .tar.gz otherwise.
# Usage: scripts/pack-cli.sh FOLDER
if [ $# -ne 1 ] || [ ! -d "$1" ]; then
    echo "usage: $0 FOLDER" >&2
    exit 2
fi
dir=$(cd "$(dirname "$1")" && pwd)
name=$(basename "$1")
case $name in
    runnir-cli-*-windows-*)
        rm -f "$dir/$name.zip"
        (cd "$dir" && zip -qrX "$name.zip" "$name")
        echo "$dir/$name.zip"
        ;;
    runnir-cli-*)
        # No extended attributes: macOS tar adds them (com.apple.provenance) as
        # headers other tars warn about; nothing in the archive needs them.
        rm -f "$dir/$name.tar.gz"
        (cd "$dir" && COPYFILE_DISABLE=1 tar --no-xattrs -czf "$name.tar.gz" "$name")
        echo "$dir/$name.tar.gz"
        ;;
    *)
        echo "$name is not a folder from stage-cli.sh" >&2
        exit 2
        ;;
esac
