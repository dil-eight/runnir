#!/bin/sh
set -eu

# The Go on PATH (for example from setup-go or the developer's shell) wins;
# the usual install locations are only fallbacks for Xcode's minimal PATH.
export PATH="$PATH:/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin"

# GOTOOLCHAIN=local (below) keeps the build offline, so an older Go cannot
# switch to the version core/go.mod asks for, as it does in a shell. When the
# Go on PATH is older, use that exact toolchain if a `go` command already put
# it in the module cache; otherwise say how to update.
required=$(sed -n 's/^go \([0-9][0-9.]*\)$/\1/p' "${SRCROOT}/../../core/go.mod")
current=$(go version | sed -n 's/^go version go\([0-9][0-9.]*\).*/\1/p')
# A Go whose version does not read as X.Y.Z (a devel build) is left to go.
if [ -n "$current" ] && [ "$(printf '%s\n%s\n' "$required" "$current" | sort -V | head -n 1)" != "$required" ]; then
    case "$(uname -m)" in
        arm64) host=arm64 ;;
        *) host=amd64 ;;
    esac
    toolchain="$(cd / && go env GOMODCACHE)/golang.org/toolchain@v0.0.1-go${required}.darwin-${host}/bin"
    if [ -x "${toolchain}/go" ]; then
        export PATH="${toolchain}:$PATH"
    else
        echo "error: Runnir Core needs Go ${required}; the Go on PATH is ${current}. Update it, for example: brew upgrade go" >&2
        exit 1
    fi
fi

export CGO_ENABLED=0
export GOOS=darwin
export GOTOOLCHAIN=local
export GOCACHE="${DERIVED_FILE_DIR}/go-cache"
export GOPATH="${DERIVED_FILE_DIR}/go-path"
export GOTELEMETRY=off

destination="${TARGET_BUILD_DIR}/${CONTENTS_FOLDER_PATH}/Helpers"
licenses="${TARGET_BUILD_DIR}/${UNLOCALIZED_RESOURCES_FOLDER_PATH}/Licenses"
mkdir -p "$destination" "$licenses" "${DERIVED_FILE_DIR}/core"
cd "${SRCROOT}/../../core"

# Analytics are sent only by the builds of a tag, which the release workflow
# gives the PostHog project (RUNNIR_POSTHOG_PROJECT_TOKEN and
# RUNNIR_POSTHOG_HOST); Runnir Dev and Runnir Local count but never send.
posthog_token=""
posthog_host=""
case "${RUNNIR_BUILD:-}" in
    alpha | beta | release)
        posthog_token="${RUNNIR_POSTHOG_PROJECT_TOKEN:-}"
        posthog_host="${RUNNIR_POSTHOG_HOST:-}"
        ;;
esac
buildinfo=runnir/core/internal/buildinfo
# The build (RUNNIR_BUILD) tells `runnir-core mcp` its app's data folder.

for arch in $ARCHS; do
    case "$arch" in
        arm64) export GOARCH=arm64 ;;
        x86_64) export GOARCH=amd64 ;;
        *) echo "Unsupported macOS architecture" >&2; exit 1 ;;
    esac
    go build -trimpath -ldflags "-X ${buildinfo}.Version=${MARKETING_VERSION} -X ${buildinfo}.Build=${RUNNIR_BUILD:-} -X ${buildinfo}.PostHogProjectToken=${posthog_token} -X ${buildinfo}.PostHogHost=${posthog_host}" \
        -o "${DERIVED_FILE_DIR}/core/runnir-${arch}" ./cmd/runnir
done

# ions for local runs, built from the version pinned in third_party/ions
# (ADR 0006); go.sum checks every module it is built from.
cd "${SRCROOT}/../../third_party/ions"
for arch in $ARCHS; do
    case "$arch" in
        arm64) export GOARCH=arm64 ;;
        x86_64) export GOARCH=amd64 ;;
    esac
    go build -trimpath -ldflags "-s -w" -o "${DERIVED_FILE_DIR}/core/ions-${arch}" github.com/dil-eight/ions/cmd/ions
done

# Runnir's license and the notices of everything the app ships, ions's
# included (B49): generated and committed by scripts/update-notices.sh.
for file in notices.json Runnir-LICENSE.txt; do
    cp "${SRCROOT}/../../licenses/${file}" "${licenses}/${file}"
    chmod 0644 "${licenses}/${file}"
done

# Xcode's ARCHS is a trusted, whitespace-separated build setting.
for helper in runnir ions; do
    set --
    for arch in $ARCHS; do
        set -- "$@" "${DERIVED_FILE_DIR}/core/${helper}-${arch}"
    done
    name="$helper"
    [ "$helper" = runnir ] && name=runnir-core
    /usr/bin/lipo -create "$@" -output "${destination}/${name}"
done

# The helpers run with the hardened runtime and no entitlements: no App
# Sandbox to inherit (ADR 0005).
if [ "${CODE_SIGNING_ALLOWED:-NO}" = YES ]; then
    for name in runnir-core ions; do
        /usr/bin/codesign --force --options runtime \
            --sign "${EXPANDED_CODE_SIGN_IDENTITY:--}" \
            "${destination}/${name}"
    done
fi
