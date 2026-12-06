#!/usr/bin/env bash

android_build_project() {
    printf '%s-build/project\n' "$1"
}

android_release_apk() {
    printf '%s/android/app/build/outputs/apk/release/app-release.apk\n' "$(android_build_project "$1")"
}

android_sync_build_source() {
    local source=$1 project=$2
    mkdir -p "$project" || return
    rsync -a --delete \
        --exclude='/.git' --exclude='/.android-toolchain/' \
        --exclude='/.expo/' --exclude='/.gradle/' --exclude='/android/' \
        --exclude='/node_modules/' --exclude='/rendererBundle.generated.js' \
        --exclude='/modules/termux-native/android/.gradle/' \
        --exclude='/modules/termux-native/android/.cxx/' \
        --exclude='/modules/termux-native/android/build/' \
        "$source/" "$project/"
}

android_env() {
    local root sdk java studio jbr
    root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
    sdk="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
    if [[ -z "$sdk" ]]; then
        for sdk in "$root/.android-toolchain/sdk" "$HOME/Android/Sdk" "$HOME/Library/Android/sdk" /opt/android-sdk; do
            [[ -d "$sdk" ]] && break
        done
    fi
    if [[ ! -d "$sdk" ]]; then
        echo "Android SDK missing. Set ANDROID_HOME to an installed Android SDK." >&2
        return 1
    fi
    export ANDROID_HOME="$sdk" ANDROID_SDK_ROOT="$sdk"

    if [[ -z "${JAVA_HOME:-}" ]]; then
        if [[ "$(uname -s)" == Darwin ]] && [[ -x /usr/libexec/java_home ]]; then
            JAVA_HOME=$(/usr/libexec/java_home -v 17 2>/dev/null || true)
        fi
        if [[ -z "${JAVA_HOME:-}" ]]; then
            # Prefer JDK 17 for Gradle itself as well as for Java compilation.
            for jbr in /usr/lib/jvm/* "${GRADLE_USER_HOME:-$HOME/.gradle}"/jdks/*; do
                if [[ -x "$jbr/bin/java" && -f "$jbr/release" ]] &&
                    grep -Eq '^JAVA_VERSION="17([."]|$)' "$jbr/release"; then
                    JAVA_HOME="$jbr"
                    break
                fi
            done
        fi
        if [[ -z "${JAVA_HOME:-}" ]]; then
            for studio in "${ANDROID_STUDIO_HOME:-}" "$root/.android-toolchain/android-studio" \
                "$HOME/.local/share/android-studio" /opt/android-studio \
                "/Applications/Android Studio.app" "$HOME/Applications/Android Studio.app"; do
                [[ -n "$studio" ]] || continue
                for jbr in "$studio/Contents/jbr/Contents/Home" "$studio/jbr/Contents/Home" "$studio/jbr"; do
                    if [[ -x "$jbr/bin/java" ]]; then
                        JAVA_HOME="$jbr"
                        break 2
                    fi
                done
            done
        fi
        if [[ -z "${JAVA_HOME:-}" ]] && java=$(command -v java); then
            # The macOS Java shim can exist even when no JDK is installed.
            if jbr=$("$java" -XshowSettings:properties -version 2>&1 |
                awk -F ' = ' '/^[[:space:]]*java.home = / { print $2 }'); then
                JAVA_HOME="$jbr"
            fi
        fi
    fi
    if [[ -z "${JAVA_HOME:-}" || ! -x "$JAVA_HOME/bin/java" ]]; then
        echo "Java missing. Set JAVA_HOME to a JDK or ANDROID_STUDIO_HOME to Android Studio." >&2
        return 1
    fi
    export JAVA_HOME
    export PATH="$ANDROID_HOME/cmdline-tools/latest/bin:$ANDROID_HOME/platform-tools:$ANDROID_HOME/emulator:$JAVA_HOME/bin:$PATH"
}

android_launch() {
    local apk=$1 fresh=${2:-false} package=in.rocklab.federaide
    local installed result expected actual paths base_apk
    if command -v sha256sum >/dev/null; then
        expected=$(sha256sum < "$apk")
    else
        expected=$(shasum -a 256 < "$apk")
    fi
    expected=${expected%%[[:space:]]*}
    if [[ "$fresh" == true ]]; then
        installed=$(adb shell pm list packages "$package" | tr -d '\r') || return
        if grep -Fxq "package:$package" <<<"$installed"; then
            echo "Uninstalling FEDERaiDE and clearing its app data on $ANDROID_SERIAL."
            adb uninstall "$package" || return
        fi
        adb install "$apk" || return
    else
        adb install -r "$apk" || return
    fi
    base_apk=""
    if paths=$(adb shell pm path "$package" | tr -d '\r'); then
        base_apk=$(awk '/^package:.*\/base\.apk$/ {sub(/^package:/, ""); print; exit}' <<<"$paths")
    fi
    if [[ -n "$base_apk" ]] && actual=$(adb shell sha256sum "$base_apk" 2>/dev/null | tr -d '\r'); then
        if [[ "${actual%%[[:space:]]*}" != "$expected" ]]; then
            echo "Installed APK differs from $apk on $ANDROID_SERIAL." >&2
            return 1
        fi
        echo "Verified installed APK SHA-256 $expected"
    else
        echo "ADB installed the APK. Its installed SHA-256 was unavailable on $ANDROID_SERIAL." >&2
    fi
    result=$(adb shell am start -W -a android.intent.action.MAIN -c android.intent.category.LAUNCHER \
        -p "$package") || return
    printf '%s\n' "$result"
    grep -q '^Status: ok' <<<"$result"
}
