# Build and maintain FEDERaiDE Mobile

For install instructions and an overview of the app, see the [user guide](../README.md). Repository conventions, ownership, and regression checks are in [AGENTS.md](../AGENTS.md).

## Build an Android release

The GitHub Actions release build uses Node.js 24, Go 1.27.4, JDK 17, Android NDK r27d (`27.3.13750724`), and Android SDK CMake 3.22.1. Local builds also need Git, curl, rsync, and Android SDK build tools. The scripts honor `ANDROID_HOME`, `JAVA_HOME`, and `ANDROID_STUDIO_HOME`.

```sh
./buildgradle.sh --build-only
```

The default release ABI is ARM64. Expo, Gradle, and npm write generated files to `../FederaideMobile-build/project`. The verified APK is at `../FederaideMobile-build/project/android/app/build/outputs/apk/release/app-release.apk`. The device test launcher logs to `../FederaideMobile-build/android-build.log`. After active builds and tests finish, the sibling build directory can be removed to reclaim space. The build recreates it.

### Upstream and packaged runtimes

Android prebuild archives the exact Fedlite release in the `core` field of [VERSION](../VERSION) and stages the Mobile bridge in its Go module. CI fetches that tag from upstream. A local tagged clone can be selected with `FEDLITE_SOURCE_REPO`. Update the release pin when adopting a verified upstream change.

Gradle packages the compiled bridge and Git launcher as native libraries. Android extracts the executables to its installed library directory. The APK also includes the Termux bootstrap. The ARM64 bootstrap comes from the repository. For an x86-64 emulator build, the scripts download a checksum-pinned x86-64 bootstrap.

`fpkg` downloads verified, prebuilt toolchain releases. Those packages are built by the separate FedPackages workflow. [FedPackages releases](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FedPackages/releases)

## Test locally

| Task | Command |
| --- | --- |
| Run WebView and protocol regressions | `node --test scripts/mobile-ui.test.cjs` |
| Test Bengali team switching, restart and NoMem with a host build of the Go bridge | `npm ci --prefix scripts/team-switch && TEST_BRIDGE=/absolute/path/to/mobile-bridge node --test scripts/team-switch/locale.test.cjs` |
| Run the bridge race suite from the staged Go module | `go test -race -mod=mod ./cmd/mobile` |
| Run bridge tests as part of the release build | `FEDERAIDE_VERIFY_BRIDGE=1 ./buildgradle.sh --build-only` |
| Build, install, and launch on an emulator | `./teststudio.sh --emulator` |
| Run Expo Fast Refresh on the emulator | `./teststudio.sh --live` |
| Build, install, and launch on a connected ARM64 phone | `./teststudio.sh --device` |
| Install an existing APK on a connected phone | `./teststudio.sh --device --apk /path/to/app.apk` |

Use an AVD whose architecture matches the emulator host. Set `ANDROID_AVD` or `ANDROID_SERIAL` to select a specific virtual device or phone. The emulator and phone keep separate app data. Rerun the build after Go or native changes during a live test. The generated Android project reflects the most recently selected ABI, so build the ARM64 release separately after using an x86-64 AVD.

## Bridge, storage, and compatibility

- The Android bridge exchanges newline-delimited JSON over private stdin and stdout. The startup announcement carries version and setup metadata. Startup status can be queried before unlocking. Authenticated requests carry an ID, action, and keystore password.
- Native React passes the password directly to the bridge. The optional biometric unlock stores it using SecureStore authentication. Keep secret values out of WebView payloads, command-line arguments, environment variables, and logs.
- The default workspace is `~/FederaideDefaultWorkspace` on new installs. Existing teams keep their workspace paths. Their keyring stays under `~/.fedlite`. New installs store settings under `~/.federaide/core`. Users can open legacy workspace files in the IDE. Legacy Python-era agent configuration, chat history, schedules, and credentials stay on disk and need a separate migration to the Lite formats. Check legacy team Git behavior separately from IDE Git, which delegates operations and credential handling to Fedlite.
- Mobile owns its translation catalog in [assets/ui_text_mobile.csv](../assets/ui_text_mobile.csv). The initial language follows the device locale and missing entries fall back to English. User-selected language is saved in Fedlite settings. Tool responses, shell output, and user labels are rendered as data.
- Tool activity replays silently. Terminal file diffs use bounded workspace snapshots, and built-in edit previews are reconstructed from saved chat data. The IDE uses Highlight.js and supports UTF-8 text buffers up to 1 MiB.
