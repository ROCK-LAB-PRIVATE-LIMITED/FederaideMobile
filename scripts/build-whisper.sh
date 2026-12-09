#!/usr/bin/env bash
set -euo pipefail

output="$1"
license="$2"
abi="${FEDERAIDE_ANDROID_ABI:-arm64-v8a}"
sdk="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
ndk="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-$sdk/ndk/27.3.13750724}}"
cmake="$sdk/cmake/3.22.1/bin/cmake"
if [[ ! -x "$cmake" ]]; then
    cmake=$(command -v cmake) || { echo "Install Android SDK CMake 3.22.1 or put cmake on PATH." >&2; exit 1; }
fi
if [[ ! -f "$ndk/build/cmake/android.toolchain.cmake" ]]; then
    echo "Android NDK CMake toolchain missing at $ndk." >&2
    exit 1
fi

version=v1.8.3
temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT
archive="${FEDERAIDE_WHISPER_SOURCE_ARCHIVE:-$temporary/whisper.tar.gz}"
if [[ -z "${FEDERAIDE_WHISPER_SOURCE_ARCHIVE:-}" ]]; then
    curl --fail --location --retry 3 --silent --show-error \
        "https://codeload.github.com/ggml-org/whisper.cpp/tar.gz/refs/tags/$version" -o "$archive"
fi
mkdir "$temporary/source"
tar -xzf "$archive" --strip-components=1 -C "$temporary/source"
"$cmake" -S "$temporary/source" -B "$temporary/build" \
    -DCMAKE_TOOLCHAIN_FILE="$ndk/build/cmake/android.toolchain.cmake" \
    -DANDROID_ABI="$abi" -DANDROID_PLATFORM=android-24 -DANDROID_STL=c++_static \
    -DANDROID_SUPPORT_FLEXIBLE_PAGE_SIZES=ON -DCMAKE_BUILD_TYPE=Release \
    -DBUILD_SHARED_LIBS=OFF -DGGML_NATIVE=OFF -DGGML_OPENMP=OFF \
    -DWHISPER_BUILD_EXAMPLES=ON -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_SERVER=OFF
"$cmake" --build "$temporary/build" --target whisper-cli --parallel 4
install -m 755 "$temporary/build/bin/whisper-cli" "$output"
mkdir -p "$(dirname "$license")"
install -m 644 "$temporary/source/LICENSE" "$license"
