#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
source "$root/scripts/android-env.sh"
apk="${1:-$(android_release_apk "$root")}"
if [[ ! -f "$apk" ]]; then
    echo "APK missing: $apk" >&2
    exit 1
fi
android_env

build_tools=""
for candidate in "$ANDROID_HOME"/build-tools/*; do
    if [[ -x "$candidate/apksigner" && -x "$candidate/aapt" ]]; then
        build_tools="$candidate"
    fi
done
if [[ -z "$build_tools" ]]; then
    echo "Android Build Tools with apksigner and aapt are required to verify the APK." >&2
    exit 1
fi

"$build_tools/apksigner" verify "$apk"
badging=$("$build_tools/aapt" dump badging "$apk")
if [[ "$badging" != "package: name='in.rocklab.federaide'"* || "$badging" != *"launchable-activity:"* ]]; then
    echo "APK has an unexpected package ID or no launchable activity." >&2
    exit 1
fi
manifest=$("$build_tools/aapt" dump xmltree "$apk" AndroidManifest.xml)
if ! grep -Eq 'android:extractNativeLibs.*(0xffffffff|true)' <<<"$manifest"; then
    echo "APK must extract the native bridge to Android's executable library directory." >&2
    exit 1
fi
if [[ "$manifest" != *'com.federaide.terminal.IDEShareProvider'* || "$manifest" != *'in.rocklab.federaide.ide-share'* ]]; then
    echo "APK is missing the IDE share provider." >&2
    exit 1
fi

entries=$(unzip -Z1 "$apk")
abi="${2:-}"
if [[ -z "$abi" ]]; then
    if grep -Fxq 'assets/bootstrap-x86_64.zip' <<<"$entries"; then
        abi=x86_64
    else
        abi=arm64-v8a
    fi
fi
case "$abi" in
    arm64-v8a) bootstrap=bootstrap-aarch64.zip; machine="183 0" ;;
    x86_64) bootstrap=bootstrap-x86_64.zip; machine="62 0" ;;
    *) echo "Unsupported APK architecture: $abi" >&2; exit 2 ;;
esac

temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT
unzip -tq "$apk"
unzip -p "$apk" assets/fpkg > "$temporary/fpkg"
cmp "$root/modules/termux-native/android/src/main/assets/fpkg" "$temporary/fpkg"
unzip -p "$apk" "assets/$bootstrap" > "$temporary/bootstrap.zip"
if [[ "$abi" == arm64-v8a ]]; then
    cmp "$root/assets/$bootstrap" "$temporary/bootstrap.zip"
else
    checksum=$(<"$root/scripts/termux-x86_64.sha256")
    if command -v sha256sum >/dev/null; then
        printf '%s  %s\n' "$checksum" "$temporary/bootstrap.zip" | sha256sum --check --status
    else
        printf '%s  %s\n' "$checksum" "$temporary/bootstrap.zip" | shasum -a 256 --check --status
    fi
fi

for library in libfedlite_mobile.so libfedlite_git.so libtermux.so libtermux-exec.so; do
    elf="$temporary/$library"
    unzip -p "$apk" "lib/$abi/$library" > "$elf"
    signature=$(LC_ALL=C od -An -t u1 -N 6 "$elf" | awk '{$1=$1; print}')
    if [[ "$signature" != "127 69 76 70 2 1" ]] ||
        [[ "$(LC_ALL=C od -An -t u1 -j 18 -N 2 "$elf" | awk '{$1=$1; print}')" != "$machine" ]]; then
        echo "Unexpected native executable ABI: $library" >&2
        exit 1
    fi
done

if ! grep -Fxq 'assets/index.android.bundle' <<<"$entries"; then
    echo "APK is missing the embedded React Native bundle." >&2
    exit 1
fi
if grep -Eq '^assets/(install\.sh|mobile_bridge_termux\.py|federate/)' <<<"$entries"; then
    echo "APK still contains the legacy Python harness assets." >&2
    exit 1
fi
echo "Verified APK signature, app ID, launcher, $abi bridge and Termux libraries, and bootstrap bytes."
