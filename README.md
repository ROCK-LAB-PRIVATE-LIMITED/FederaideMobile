# FederaideMobile
Android version of FEDERaiDE harness, running directly on your phone, with no cloud dependencies or subscriptions.

## Android build

FederaideMobile compiles its Go bridge against the exact Federaide Lite commit
in `bridge/federaide-lite.commit` during Expo Android prebuild. It stages that
commit in a temporary directory and copies the Mobile-owned endpoint into the
staged Go module. The upstream repository needs no Mobile release or source
changes. Gradle packages the resulting arm64 executable in the APK's native
libraries so Android can launch it from the installed app's executable
directory. The phone uses the existing Termux bootstrap, with the engine
already packaged in the APK.

The build machine needs Git, curl, Go 1.27.4, and Android NDK r27d
(`27.3.13750724`). The CI APK workflow installs Go and the NDK. For a local
build with an existing upstream clone, set `FEDLITE_SOURCE_REPO` to its
directory before running `npx expo prebuild --platform android --clean`.
Update the pinned commit deliberately when taking an upstream change. Mobile
owns `assets/ui_text_mobile.csv` independently of the upstream catalog.

Build and verify an ARM64 release APK with `./buildgradle.sh --build-only`.
The scripts honor `ANDROID_HOME` and `JAVA_HOME` and can use the Java runtime
in `ANDROID_STUDIO_HOME`.

### Emulator and phone testing

- `./teststudio.sh` selects the local emulator, starts the configured virtual
  device if needed, and builds, installs, and launches the app. On x86-64 Linux,
  use an x86-64 AVD. Its APK uses an x86-64 Lite bridge and a checksum-pinned
  Termux bootstrap downloaded at build time. On an ARM64 host, use an ARM64 AVD.
- `./teststudio.sh --live` installs a debug build on the emulator and starts
  Expo's development server for Fast Refresh. JavaScript edits update the
  running app. Rerun the command after changing Go or native code so it can
  rebuild the native project.
- `./teststudio.sh --device` uses a connected ARM64 phone. To reuse a release
  APK, run `./teststudio.sh --device --apk /path/to/app.apk`.

Use `ANDROID_AVD` to select an AVD when several exist and `ANDROID_SERIAL`
when several matching devices are connected. The launcher preserves app data.
The emulator and phone keep separate installations. The local Android build
directory contains the most recently selected architecture. Build the ARM64
release separately when you need its APK.

## Mobile Fedlite interface

- Tap the terminal icon for an expanded Termux Bash shell. Show the same shell
  inline to return to chat. Shell state stays live while the Android bridge runs.
- Type `/` to browse commands and complete their arguments. Address named agents with
  `@Agent` or `@@Agent` for sequential or parallel work. Agent activity and
  subagent reports appear alongside the conversation.
- Tool cards show status, expandable output, edit previews, and file diffs
  observed during terminal work. Collapsed terminal output shows its latest line.
  Terminal diffs cover bounded text snapshots
  inside the workspace. Built-in edit previews replay with saved chats.
- The read-only Inner Life inspector uses Fedlite's effective values, groups dormant
  emotions, and shows drives, relationships, desires, and sentiments.
- Android UI copy lives in `assets/ui_text_mobile.csv`. Mobile selects a catalog
  language from the device locale and falls back to English for missing entries.
  Use `/settings language` to pick a language or `/settings language hi` to switch
  directly. The preference is saved in Fedlite settings.
  Tool responses, shell output, and user-defined labels render as data.

## Bridge authentication

The bridge exchanges newline-delimited JSON over private stdin and stdout
pipes. Every request carries its ID, action, and keystore password. A fresh
install requires an explicit password setup request, and an existing
keystore requires its existing password. The Android unlock screen can
store the password with SecureStore biometric authentication. The app
sends the password directly to the bridge from native React code. It keeps
the password out of WebView messages, command-line arguments, and environment
variables. The initial protocol announcement contains only version metadata.

An existing `FederateWorkspace` directory continues to be used for files.
The Lite agent data, settings, chats, and keystore use the Lite format.
Python-era agent configuration, chat history, scheduled routines, and
credentials are retained on disk and require a separate migration. The
bridge supports registering, switching, and unregistering local Lite teams.
Legacy Git actions still need compatibility work.
