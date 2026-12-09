# FederaideMobile
Android version of FEDERaiDE harness, running directly on your phone, with no cloud dependencies or subscriptions.

## Go in the embedded terminal

```sh
fpkg install go
```

`fpkg` downloads verified, prebuilt packages from the public
[FEDERaiDE toolchain releases](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FedPackages/releases).
The packages are built by GitHub Actions. Run the same command to install a
new release.

## Android build

FederaideMobile compiles its Go bridge against the Federaide Lite release tag
in `bridge/federaide-lite.version` during Expo Android prebuild. It stages that
tag in a temporary directory and copies the Mobile-owned endpoint into the
staged Go module. The upstream repository needs no Mobile release or source
changes. Gradle packages the resulting arm64 executable in the APK's native
libraries so Android can launch it from the installed app's executable
directory. The phone uses the existing Termux bootstrap, with the engine
already packaged in the APK.

The build machine needs Git, rsync, Node.js, curl, Go 1.27.4, and Android NDK r27d
(`27.3.13750724`). The CI APK workflow installs Go and the NDK. For a local
build with an existing upstream clone, set `FEDLITE_SOURCE_REPO` to its
directory before running `./buildgradle.sh --build-only`.
Update the pinned release tag deliberately when taking an upstream change. Mobile
owns `assets/ui_text_mobile.csv` independently of the upstream catalog.

Build and verify an ARM64 release APK with `./buildgradle.sh --build-only`.
The scripts honor `ANDROID_HOME` and `JAVA_HOME` and can use the Java runtime
in `ANDROID_STUDIO_HOME`.

The build scripts mirror the working source tree into `../FederaideMobile-build/project`.
Expo, Gradle, and npm write their project files there. The release APK is at
`../FederaideMobile-build/project/android/app/build/outputs/apk/release/app-release.apk`.
The test launcher writes `../FederaideMobile-build/android-build.log`.
To reclaim the build space, remove the sibling `FederaideMobile-build` directory
after stopping any active build or live test. The next build recreates it.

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
- Consecutive successful calls to the same tool by the same agent show as a counted group in
  compact mode, including when loading a saved chat. Hold a tool or group to
  expand from compact to preview to full output. Tap to collapse one level. Use
  `/settings tool_display preview` or `/settings tool_display compact` to set the
  default. Compact terminal activity shows the latest output line as it arrives.
  Per-file diff summaries stay visible at every level. Terminal diffs cover bounded
  workspace snapshots, and built-in edit previews replay with saved chats.
- Elapsed time and tool countdowns appear in compact rows. Provider retries show
  above the composer. Images stay visible in chat and tool rows, and expanding a
  workspace PDF loads all pages as you scroll.
- The read-only Inner Life inspector uses Fedlite's effective values, groups dormant
  emotions, and shows drives, relationships, desires, and sentiments.
- Android UI copy lives in `assets/ui_text_mobile.csv`. Mobile selects a catalog
  language from the device locale and falls back to English for missing entries.
  Use `/settings language` to pick a language or `/settings language hi` to switch
  directly. The preference is saved in Fedlite settings.
  Tool responses, shell output, and user-defined labels render as data.

## Voice

Open **Voice** just above **Global Settings** in the chat drawer. The switch beside it pauses speech and dictation until you turn Voice back on. Your profiles and model downloads stay saved. Under **Agent speech**, choose an agent and a provider, save the profile, then use the play button on that agent’s replies. Automatic reading is optional per agent and plays new replies while the app is in the foreground. A spinner shows while speech is generated. Replay uses the app’s private audio cache for up to 24 hours.

- **ElevenLabs** requires your own API key. Enter the team's API key from Agent speech or Dictation. Both tabs and all agents on that team use the same key. The defaults are Eleven v4 Turbo for speech and Scribe v2 for dictation. Leave **Voice ID** empty to match an available default voice to the agent’s pronouns where possible. To use a custom voice, design and save it in the ElevenLabs dashboard, then enter its ID. The free subscription includes 10,000 monthly credits and three Voice Design slots. Free output is for non-commercial use with attribution. Usage depends on the selected model and account plan. [ElevenLabs pricing](https://elevenlabs.io/pricing) · [Billing and usage](https://elevenlabs.io/docs/overview/administration/billing)
- **Compatible server** accepts an OpenAI-compatible base URL such as `http://192.168.1.2:8080/v1`, the server’s model identifier, and an optional voice name or ID for speech. Use a model that supports the audio endpoint you need. A compatible server can use a bearer key over HTTPS. [llama.cpp server reference](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md)

- **Qwen3-TTS VoiceDesign (GGML)** connects to `qwentts.cpp` running the 1.7B VoiceDesign checkpoint. Set a **Voice description** for each agent, such as a warm alto with clear diction. Use **Delivery instruction** for a persistent speaking style, and enable **Follow agent mood** to add the agent’s current emotion at synthesis time. The app sends these as instructions alongside the dialogue.
- **Qwen3-TTS compatible API** also supports endpoints that select VoiceDesign or CustomVoice through `task_type`. VoiceDesign uses a description. CustomVoice uses a named speaker and accepts delivery instructions when the model supports them.

For the native GGML option, use the VoiceDesign talker and its matching codec from the [qwentts.cpp GGUF repository](https://huggingface.co/Serveurperso/Qwen3-TTS-GGUF). Run `tts-server` on your LAN host:

```sh
./build/tts-server \
  --model models/qwen-talker-1.7b-voicedesign-Q8_0.gguf \
  --codec models/qwen-tokenizer-12hz-Q8_0.gguf \
  --host 192.168.1.2 --port 8080 --alias qwen3-tts-voicedesign
```

Replace the bind address with your host’s LAN address. In Voice, set the server URL to that address and port. The default model field matches the alias in this command. [qwentts.cpp server](https://github.com/ServeurpersoCom/qwentts.cpp)

Mainline `llama-tts` documents Qwen3-TTS Base, and `llama-server` ignores speech instructions. Existing llama.cpp Base profiles remain editable, and the VoiceDesign option requires an instruction-capable server. [llama.cpp Qwen3-TTS notes](https://github.com/ggml-org/llama.cpp/blob/master/docs/multimodal/tts.md#qwen3-tts) · [llama-server speech API](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md#post-v1audiospeech-openai-compatible-speech-api)

Set **Dictation** independently. For offline dictation, choose **On-device Whisper**, choose a model from the dropdown, download it, and save. Small English is the default. Small and Medium offer English-only and multilingual weights. Large v3 uses the same weights for English mode and multilingual auto-detection. The quantized models take about 190 MB, 539 MB, or 1.08 GB respectively. The APK includes whisper.cpp and your recording stays on the device in this mode. ElevenLabs and compatible transcription servers are also available. [Whisper models](https://huggingface.co/ggerganov/whisper.cpp)

Hold **Send** until the second haptic confirms the microphone is active. Release to transcribe into the composer. Review the draft and tap **Send** to submit. Voice settings and keys are stored in the encrypted keyring. Remote speech and dictation send the requested content to the selected provider.

## Mobile IDE

Use `/ide` or the workspace button to browse files, and `/ide path` to open a
file or directory directly. Editor tabs retain their own drafts while you work.
Use **CSV grid** to edit cells, rows, and columns, or switch back to the source.
**Changes** shows a diff against the version opened in the editor or the latest
detected version on disk.

**Run** saves the file and opens an interactive execution tab in its directory.
Each tab has its own terminal and remains available after the program returns.
Use `/runsettings` or `/runsettings language` to configure the executable and
arguments. Runners use interpreters and compilers installed in Termux. The editor
bundles Highlight.js grammars and supports UTF-8 text files up to 1 MiB.

Open **Workspace actions → Git** in the folder browser to review changes and
diffs, stage files, manage commits and branches, or configure an HTTPS origin
and fetch, pull, or push. Fedlite handles Git operations and stores the remote
credentials in its keystore. The PAT is entered in a native Android form.

## Bridge authentication

The bridge exchanges newline-delimited JSON over private stdin and stdout
pipes. Every request carries its ID, action, and keystore password. A fresh
install requires an explicit password setup request, and an existing
keystore requires its existing password. The Android unlock screen can
store the password with SecureStore biometric authentication. The app
sends the password directly to the bridge from native React code. It keeps
the password out of WebView messages, command-line arguments, and environment
variables. The initial protocol announcement contains only version metadata.

The app starts in `~/FedLiteWorkspace`. You can open an existing
`~/FederateWorkspace` from the IDE or set it as your working directory for the session.
The Lite agent data, settings, chats, and keystore use the Lite format.
Python-era agent configuration, chat history, scheduled routines, and
credentials are retained on disk and require a separate migration. The
bridge supports registering, switching, and unregistering local Lite teams.
Legacy Git actions still need compatibility work.
