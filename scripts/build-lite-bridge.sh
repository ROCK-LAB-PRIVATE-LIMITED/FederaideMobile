#!/usr/bin/env bash
set -euo pipefail

app_root=$(cd "$(dirname "$0")/.." && pwd)
pin=$(<"$app_root/bridge/federaide-lite.commit")
if [[ ! "$pin" =~ ^[0-9a-f]{40}$ ]]; then
    echo "Expected a full upstream commit SHA in bridge/federaide-lite.commit." >&2
    exit 1
fi
case "${FEDERAIDE_ANDROID_ABI:-arm64-v8a}" in
    arm64-v8a) go_arch=arm64; ndk_target=aarch64-linux-android21 ;;
    x86_64) go_arch=amd64; ndk_target=x86_64-linux-android21 ;;
    *) echo "Unsupported FEDERAIDE_ANDROID_ABI: $FEDERAIDE_ANDROID_ABI" >&2; exit 2 ;;
esac
ndk_version=27.3.13750724
ndk="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}/ndk/$ndk_version}}"
compiler="${ANDROID_CC:-}"
if [[ -z "$compiler" ]]; then
    case "$(uname -s)" in
        Linux) host=linux-x86_64 ;;
        Darwin) host=darwin-x86_64 ;;
        *) echo "Set ANDROID_CC to a compiler for the selected Android ABI." >&2; exit 1 ;;
    esac
    compiler="$ndk/toolchains/llvm/prebuilt/$host/bin/${ndk_target}-clang"
fi
if [[ ! -x "$compiler" ]]; then
    echo "Android NDK compiler not found at $compiler." >&2
    echo "Install the pinned NDK with sdkmanager \"ndk;$ndk_version\" or set ANDROID_NDK_HOME to an installed NDK." >&2
    exit 1
fi
if [[ "${1:-}" == --check-toolchain ]]; then
    exit 0
fi
output="$1"

temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT
source="$temporary/source"
mkdir "$source"
if [[ -n "${FEDLITE_SOURCE_REPO:-}" ]]; then
    git -C "$FEDLITE_SOURCE_REPO" archive "$pin" | tar -xf - -C "$source"
else
    upstream="$temporary/upstream"
    git init -q "$upstream"
    git -C "$upstream" fetch --quiet --depth=1 \
        https://github.com/ROCK-LAB-PRIVATE-LIMITED/federaide-lite.git "$pin"
    git -C "$upstream" archive "$pin" | tar -xf - -C "$source"
fi

# Put the Mobile-owned endpoint under the upstream module for its internal Go packages.
mkdir "$source/cmd/mobile"
cp "$app_root"/bridge/*.go "$app_root/bridge/theme-palettes.json" "$source/cmd/mobile/"
(
    cd "$source"
    if [[ "${FEDERAIDE_VERIFY_BRIDGE:-0}" == 1 ]]; then
        GOWORK=off go test -mod=mod ./cmd/mobile
    fi
    GOOS=android GOARCH="$go_arch" CGO_ENABLED=1 CC="$compiler" GOWORK=off \
        CGO_LDFLAGS="${CGO_LDFLAGS:-} -Wl,-z,max-page-size=16384" \
        go build -buildvcs=false -mod=mod -tags=netcgo -trimpath -ldflags='-s -w' \
        -o "$temporary/fedlite-mobile" ./cmd/mobile
)
install -m 0755 "$temporary/fedlite-mobile" "$output"
