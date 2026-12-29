#!/usr/bin/env bash
set -euo pipefail

printf '%s\n' 'FEDERaiDE Android release build'
root=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
cd "$root"
source "$root/scripts/android-env.sh"

launch=true
incremental=false
prepare_only=false
while [[ $# -gt 0 ]]; do
    case "$1" in
        --build-only) launch=false ;;
        --incremental) incremental=true ;;
        --prepare-only) prepare_only=true; incremental=true; launch=false ;;
        *) echo "Usage: $0 [--build-only] [--incremental] [--prepare-only]" >&2; exit 2 ;;
    esac
    shift
done

android_env
build_project=$(android_build_project "$root")
printf 'Source: %s\nBuild project: %s\nAndroid SDK: %s\nJava: %s\n' "$root" "$build_project" "$ANDROID_HOME" "$JAVA_HOME"
if node_path=$(command -v node) && [[ -x "${node_path%/*}/npm" ]]; then
    export PATH="${node_path%/*}:$PATH"
fi
for tool in node go rsync; do
    if ! command -v "$tool" >/dev/null; then
        echo "Required build tool missing: $tool" >&2
        exit 1
    fi
done

export FEDERAIDE_ANDROID_ABI="${FEDERAIDE_ANDROID_ABI:-arm64-v8a}"
case "$FEDERAIDE_ANDROID_ABI" in
    arm64-v8a) bootstrap=bootstrap-aarch64.zip ;;
    x86_64) bootstrap=bootstrap-x86_64.zip ;;
    *) echo "Unsupported FEDERAIDE_ANDROID_ABI: $FEDERAIDE_ANDROID_ABI" >&2; exit 2 ;;
esac
bash scripts/build-lite-bridge.sh --check-toolchain

if [[ -n "${FEDLITE_SOURCE_REPO:-}" ]]; then
    FEDLITE_SOURCE_REPO=$(cd "$FEDLITE_SOURCE_REPO" && pwd)
    export FEDLITE_SOURCE_REPO
else
    lite_version=$(node "$root/scripts/release-version.cjs" core)
    if [[ -d "$root/../federaide" ]] &&
        git -C "$root/../federaide" cat-file -e "refs/tags/$lite_version^{commit}" 2>/dev/null; then
        export FEDLITE_SOURCE_REPO="$root/../federaide"
    fi
fi

android_sync_build_source "$root" "$build_project"
cd "$build_project"

dependency_key=$(git hash-object package.json package-lock.json)
dependency_stamp=node_modules/.federaide-dependencies
if [[ ! -x node_modules/.bin/expo || ! -f "$dependency_stamp" ||
      "$(cat "$dependency_stamp")" != "$dependency_key" ]]; then
    if ! command -v npm >/dev/null; then
        echo "Required dependency installer missing: npm" >&2
        exit 1
    fi
    echo "Installing Expo and app dependencies"
    npm ci --legacy-peer-deps
    if [[ ! -x node_modules/.bin/expo ]]; then
        echo "The Expo CLI is missing after dependency installation." >&2
        exit 1
    fi
    printf '%s\n' "$dependency_key" > "$dependency_stamp"
fi

native_key=$(
    {
        printf '%s\n' "$FEDERAIDE_ANDROID_ABI" "$ANDROID_HOME" "${ANDROID_NDK_HOME:-}" "${ANDROID_NDK_ROOT:-}" "${ANDROID_CC:-}"
        if [[ -n "${FEDLITE_SOURCE_REPO:-}" ]]; then
            lite_version=$(node scripts/release-version.cjs core)
            git -C "$FEDLITE_SOURCE_REPO" rev-parse --verify "refs/tags/$lite_version^{commit}"
        fi
        git hash-object VERSION scripts/release-version.cjs app.json app.config.js package.json package-lock.json plugins/*.js assets/*.png bridge/* \
            scripts/parseCatalog.js assets/ui_text_mobile.csv \
            scripts/build-lite-bridge.sh scripts/bundle-chat-renderer.sh scripts/fetch-emulator-bootstrap.sh \
            scripts/termux-x86_64.sha256 assets/bootstrap-aarch64.zip \
            modules/termux-native/package.json modules/termux-native/expo-module.config.json \
            modules/termux-native/android/build.gradle
        find modules/termux-native/android/src -type f | LC_ALL=C sort | while IFS= read -r file; do
            printf '%s\n' "$file"
            git hash-object "$file"
        done
    } | git hash-object --stdin
)
stamp=android/.federaide-prebuild
if [[ "$incremental" == true && -f "$stamp" && "$(cat "$stamp")" == "$native_key" &&
      -x android/gradlew && -f rendererBundle.generated.js &&
      -f "android/app/src/main/assets/$bootstrap" &&
      -f "android/app/src/main/jniLibs/$FEDERAIDE_ANDROID_ABI/libfedlite_mobile.so" &&
      -f "android/app/src/main/jniLibs/$FEDERAIDE_ANDROID_ABI/libfedlite_git.so" ]]; then
    echo "Reusing the Android project for $FEDERAIDE_ANDROID_ABI"
else
    echo "Generating the Android project with Expo for $FEDERAIDE_ANDROID_ABI"
    ./node_modules/.bin/expo prebuild --platform android --clean --no-install
    if [[ ! -x android/gradlew ]]; then
        echo "Expo prebuild returned without generating the Android Gradle wrapper." >&2
        exit 1
    fi
    printf '%s\n' "$native_key" > "$stamp"
fi
printf 'sdk.dir=%s\n' "$ANDROID_HOME" > android/local.properties

if [[ "$prepare_only" == true ]]; then
    exit 0
fi
echo "Assembling the release APK"
(cd android && ./gradlew assembleRelease --no-daemon)

apk=$(android_release_apk "$root")
if [[ "$launch" == true ]]; then
    bash "$root/teststudio.sh" --device --apk "$apk"
else
    echo "Verifying APK at $apk"
    bash "$root/scripts/verify-apk.sh" "$apk" "$FEDERAIDE_ANDROID_ABI"
    if [[ -n "${GITHUB_OUTPUT:-}" ]]; then
        printf 'apk_path=%s\n' "$apk" >> "$GITHUB_OUTPUT"
    fi
    echo "APK: $apk"
fi
