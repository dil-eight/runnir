#!/bin/sh
set -eu

# Builds one platform's folder of the CLI archive (ADR 0009): runnir, ions,
# Runnir's license, the notices of both, and on macOS the Keychain helper
# when given. Nothing here signs: a release signs the folder before
# pack-cli.sh archives it. BUILD is the app build whose data folder and
# Keychain group the CLI uses (alpha, beta and release share the app's).
# Usage: scripts/stage-cli.sh VERSION BUILD GOOS GOARCH OUT_DIR [HELPER_APP]
if [ $# -lt 5 ] || [ $# -gt 6 ]; then
    echo "usage: $0 VERSION BUILD GOOS GOARCH OUT_DIR [HELPER_APP]" >&2
    exit 2
fi
version=$1 build=$2 goos=$3 goarch=$4 out=$5 helper=${6:-}
case $version in "" | *[!0-9A-Za-z.-]*) echo "malformed version $version" >&2; exit 2 ;; esac
case $build in alpha | beta | release | local | dev) ;; *) echo "unknown build $build" >&2; exit 2 ;; esac
case $goos in darwin | linux | windows) ;; *) echo "unsupported system $goos" >&2; exit 2 ;; esac
case $goarch in arm64 | amd64) ;; *) echo "unsupported architecture $goarch" >&2; exit 2 ;; esac
if [ -n "$helper" ]; then
    if [ "$goos" != darwin ]; then
        echo "the Keychain helper is only for macOS" >&2
        exit 2
    fi
    if [ ! -f "$helper/Contents/Info.plist" ]; then
        echo "$helper is not an app bundle" >&2
        exit 1
    fi
fi
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$out"
out=$(cd "$out" && pwd)
folder=$out/runnir-cli-$version-$goos-$goarch
rm -rf "$folder"
mkdir "$folder"
exe=
if [ "$goos" = windows ]; then exe=.exe; fi
buildinfo=runnir/core/internal/buildinfo
(
    cd "$root/core"
    CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -trimpath \
        -ldflags "-X $buildinfo.Version=$version -X $buildinfo.Build=$build" \
        -o "$folder/runnir$exe" ./cmd/runnir
)
# ions, built from the version pinned in third_party/ions (ADR 0006).
(
    cd "$root/third_party/ions"
    CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -trimpath -ldflags "-s -w" \
        -o "$folder/ions$exe" github.com/dil-eight/ions/cmd/ions
)
cp "$root/licenses/Runnir-LICENSE.txt" "$folder/LICENSE.txt"
cp "$root/core/internal/licenses/NOTICES.txt" "$folder/NOTICES.txt"
cp "$root/licenses/ions-NOTICES.txt" "$folder/ions-NOTICES.txt"
if [ -n "$helper" ]; then
    ditto "$helper" "$folder/RunnirKeychain.app"
fi
echo "$folder"
