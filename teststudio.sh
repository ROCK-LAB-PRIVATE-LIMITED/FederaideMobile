#!/usr/bin/env bash
set -euo pipefail

echo 'FEDERaiDE Android visual test'
root=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
source "$root/scripts/android-env.sh"
build_project=$(android_build_project "$root")

target=emulator
apk=""
live=false
fresh=false
while [[ $# -gt 0 ]]; do
    case "$1" in
        --emulator) target=emulator; shift ;;
        --device) target=device; shift ;;
        --live) live=true; shift ;;
        --fresh) fresh=true; shift ;;
        --help|-h)
            echo "Usage: $0 [--emulator | --device] [--apk path | --live] [--fresh]"
            echo "--fresh rebuilds from scratch unless --apk is supplied, then uninstalls the app and erases its data before installing."
            exit 0
            ;;
        --apk)
            if [[ $# -lt 2 ]]; then
                echo "--apk requires a path." >&2
                exit 2
            fi
            apk=$2
            shift 2
            ;;
        *) echo "Unknown option $1. Run $0 --help for usage." >&2; exit 2 ;;
    esac
done

if [[ "$live" == true && ( "$target" != emulator || -n "$apk" ) ]]; then
    echo "--live requires the emulator and builds the project from source." >&2
    exit 2
fi
if [[ "$live" == true && "$fresh" == true ]]; then
    echo "--fresh requires a release APK. Run without --live." >&2
    exit 2
fi
if [[ -n "$apk" && ! -f "$apk" ]]; then
    echo "APK missing: $apk. Run the visual test without --apk to build it first." >&2
    exit 1
fi

android_env
if ! command -v adb >/dev/null; then
    echo "ADB missing from the Android SDK platform-tools." >&2
    exit 1
fi

echo "Looking for an Android $target"
if [[ -z "${ANDROID_SERIAL:-}" ]]; then
    devices=$(adb devices)
    online=$(awk -v target="$target" '$2 == "device" && (($1 ~ /^emulator-/) == (target == "emulator")) { print $1 }' <<<"$devices")
    if [[ "$online" == *$'\n'* ]]; then
        echo "Multiple $target targets are online. Set ANDROID_SERIAL to select one." >&2
        exit 1
    fi
    if [[ -n "$online" ]]; then
        export ANDROID_SERIAL="$online"
    fi
fi

if [[ -z "${ANDROID_SERIAL:-}" && "$target" == device ]]; then
    echo "Connect an ARM64 Android phone with ADB enabled." >&2
    exit 1
fi
if [[ -n "${ANDROID_SERIAL:-}" ]]; then
    case "$target:$ANDROID_SERIAL" in
        emulator:emulator-*) ;;
        emulator:*) echo "ANDROID_SERIAL does not select an Android emulator." >&2; exit 1 ;;
        device:emulator-*) echo "ANDROID_SERIAL selects an emulator. Set it to the phone for --device." >&2; exit 1 ;;
    esac
fi

if [[ -z "${ANDROID_SERIAL:-}" ]]; then
    if ! command -v emulator >/dev/null; then
        echo "Android Emulator missing from the Android SDK." >&2
        exit 1
    fi
    avd="${ANDROID_AVD:-}"
    if [[ -z "$avd" ]]; then
        avds=$(emulator -list-avds)
        if [[ "$avds" == *$'\n'* ]]; then
            echo "Multiple Android Virtual Devices are available. Set ANDROID_AVD to select one." >&2
            exit 1
        fi
        avd="$avds"
    fi
    if [[ -z "$avd" ]]; then
        echo "Create a host-matching Android Virtual Device in Android Studio's Device Manager." >&2
        exit 1
    fi

    acceleration=$(emulator -accel-check 2>&1) || true
    if ! awk '/^accel:/{getline; if ($0 ~ /^0\r?$/) usable=1} END {exit !usable}' <<<"$acceleration"; then
        printf 'Android Emulator acceleration is unavailable.\n%s\n' "$acceleration" >&2
        exit 1
    fi

    port="${ANDROID_EMULATOR_PORT:-5554}"
    export ANDROID_SERIAL="emulator-$port"
    echo "Starting Android Virtual Device $avd"
    emulator -avd "$avd" -port "$port" &
    emulator_pid=$!
    deadline=$((SECONDS + 180))
    while [[ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" != 1 ]]; do
        if ! kill -0 "$emulator_pid" 2>/dev/null || (( SECONDS >= deadline )); then
            echo "Emulator did not finish booting: $avd" >&2
            exit 1
        fi
        sleep 2
    done
fi

machine=$(adb shell uname -m | tr -d '\r')
case "$target:$machine" in
    *:aarch64|*:arm64) export FEDERAIDE_ANDROID_ABI=arm64-v8a ;;
    emulator:x86_64) export FEDERAIDE_ANDROID_ABI=x86_64 ;;
    *) echo "Unsupported $target architecture: $machine" >&2; exit 1 ;;
esac

if [[ -n "$apk" && "$apk" != /* ]]; then
    apk="$PWD/$apk"
fi
cd "$root"
echo "Mobile project: $root"
build_mobile() {
    local log="${build_project%/project}/android-build.log"
    mkdir -p "$(dirname "$log")"
    echo "Build log: $log"
    if ! bash "$root/buildgradle.sh" "$@" 2>&1 | tee "$log"; then
        echo "Mobile build failed before installation. See $log." >&2
        return 1
    fi
}

if [[ "$live" == true ]]; then
    avd_name=$(adb emu avd name | awk 'NR == 1 { sub(/\r$/, ""); print }')
    if [[ -z "$avd_name" || "$avd_name" == KO* || "$avd_name" == *"Connection refused"* ]]; then
        echo "Could not read the AVD name for $ANDROID_SERIAL." >&2
        exit 1
    fi
    build_mobile --prepare-only
    echo "Starting Expo Fast Refresh on $ANDROID_SERIAL"
    (
        while sleep 1; do
            android_sync_build_source "$root" "$build_project"
        done
    ) &
    sync_pid=$!
    trap 'kill "$sync_pid" 2>/dev/null || true' EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM
    cd "$build_project"
    ./node_modules/.bin/expo run:android --device "$avd_name"
    exit
fi
if [[ -z "$apk" ]]; then
    build_args=(--build-only)
    if [[ "$fresh" == false ]]; then
        build_args+=(--incremental)
    fi
    build_mobile "${build_args[@]}"
    apk=$(android_release_apk "$root")
else
    bash "$root/scripts/verify-apk.sh" "$apk" "$FEDERAIDE_ANDROID_ABI"
fi

echo "Installing $apk on $ANDROID_SERIAL"
android_launch "$apk" "$fresh"
echo "FEDERaiDE launched on $ANDROID_SERIAL."
