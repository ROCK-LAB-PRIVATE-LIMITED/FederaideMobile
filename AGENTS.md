# Maintaining FederaideMobile

This repository owns the Android app. The desktop app, Python harness, and Go
harness are separate projects. Treat Fedlite as immutable upstream when working
here. Record upstream defects and missing APIs in [UPSTREAM_ISSUES.md](UPSTREAM_ISSUES.md).
Keep upstream fixes in Fedlite and adopt them through a release tag. The
[README](README.md) is for users. Keep build and protocol notes in the
[development guide](docs/DEVELOPMENT.md).

## Where code belongs

| Area | Location |
| --- | --- |
| React Native lifecycle, Android permissions, system notifications, and WebView entry point | `App.js`, `index.js`, `app.config.js` |
| WebView UI | `App.js` for chat shell and forms, `chatActivity.js` and `chatMedia.js` for tool activity and media, `terminalView.js` for the shell, `ideView.js` and `ideCsv.js` for the IDE, `appearanceView.js`, `rgbPicker.js`, and `innerLifeView.js` for their respective surfaces |
| Commands and protocol translation | `liteCommands.js` for slash menus and argument completion, `liteBridge.js` for requests, responses, and event translation |
| Downstream Go bridge | `bridge/protocol.go` for request routing, `bridge/hooks.go` for upstream events, `bridge/auth.go` for the keystore, and the feature files under `bridge/` |
| Android-specific integration | `modules/termux-native/` for bridge process, Android services and native capabilities, `plugins/` for generated Android project changes |
| Build and verification | `buildgradle.sh`, `teststudio.sh`, `scripts/`, and `.github/workflows/buildapk.yml` |

Use public Fedlite behavior and configuration as the source of truth for
harness features. Keep display-only adaptations downstream. The existing
`show_image` tool is a Mobile extension. Keep provider and tool metadata in
Fedlite. Report missing metadata upstream rather than maintaining a second
set of instructions for agents. Use Fedlite to validate scheduler grants, run background jobs, and launch contractor processes.

## Localization

Every app-authored string visible or announced to the user must have an ID in
`assets/ui_text_mobile.csv` with English, Bengali, and Hindi values. This
includes errors, native dialogs and notifications, placeholders, hints, media
fallbacks, accessibility labels, button titles, and dynamically generated
menu items. Reuse an ID only when its meaning is the same in context. Preserve
placeholder names such as `{agent}` and `{count}` in every language. Quote CSV
fields properly and keep IDs unique.

Use `uiText` for native or runtime text, `htmlText` when inserting text into
WebView markup, and `scriptText` or `scriptTextMap` for strings inserted into
embedded scripts. Use DOM text APIs for runtime content. Prefer structured Go
error codes mapped to CSV text in `liteBridge.js`. User content, model replies,
filenames, shell output, and provider details are data. Display these safely
and localize the app-authored labels around them. When changing the catalog,
run the UI tests and check the affected surface in all three languages.

## State and edge cases

- Treat bridge acknowledgments as authoritative for chat, team, agent, and
  mode changes. New chats, restored chats, and team switches must use the
  team's default agent and Safe mode. A refresh of the current chat leaves
  the user's current agent and mode in place. If the default is missing,
  retain a valid selection. Replay saved turns under their original authors.
  A default agent joining a restored chat uses Fedlite's existing history
  sharing and tool-visibility rules.
- No-memory chats must retain their own session identity. Verify normal and
  no-memory chat changes with running, aborted, paused, and multi-agent turns
  when taking an upstream isolation fix. Keep any late events from repainting
  a different transcript. See the upstream issue file for the history of this race.
- Keep credentials out of WebView payloads, notifications, shell arguments,
  logs, and environment variables. Native React sends the keystore password
  over the private bridge pipe. Show credential presence through masked
  placeholders. Team settings can hold credential-free HTTPS URLs. Usernames,
  tokens, and coordination secrets belong in the keystore. Use Fedlite's
  URL-scoped token storage for team repositories and relay repositories. An
  origin change with a blank PAT invalidates the previous PAT before saving
  the URL, including legacy credentials that have never been used.
- Keep the inline and expanded terminal tied to one Termux shell. IDE
  execution tabs have independent PTYs. Preserve scroll, input, and lifecycle
  behavior when changing either surface. IDE Git uses `bridge/ide_git.go`
  and the upstream `gitrepo` and `gitauth` packages. Keep the Git PAT form
  native and send its values directly to the private bridge. Verify nested file selection, parent
  navigation, and open/share/delete paths separately from the text and CSV
  editors. Use the same PDF rendering and sharing paths where possible.
- Tool rows have three levels of detail. Keep live terminal output, timers,
  file diff summaries, and image previews available when collapsed. Saved
  history replay is silent. Omit the tool timing line for turns with zero
  tool calls. Treat response and tool events as per-agent activity.
- Apply the selected palette directly to themed surfaces, text, and links.
  The light/dark toggle controls the unthemed chat canvas. Keep font roles,
  corner radius, and panel feathering in Appearance. Check preview, save,
  close, and reload behavior, including saved zero values.

## Building and checking changes

- `bridge/federaide-lite.version` is the release pin for CI and local builds.
  `scripts/build-lite-bridge.sh` archives that exact tag and stages the
  downstream bridge inside the upstream Go module. Use a local tagged clone
  via `FEDLITE_SOURCE_REPO` when available. Never build against a moving branch.
- Run `node --test scripts/mobile-ui.test.cjs` for WebView and protocol
  regressions. For Go changes, run `go test -race -mod=mod ./cmd/mobile` from
  the staged Fedlite module. Setting `FEDERAIDE_VERIFY_BRIDGE=1` also runs the
  bridge suite during the Android build.
- Build with `./buildgradle.sh --build-only`. Generated Expo, Gradle, and npm
  files belong in `../FederaideMobile-build/project`. Build and CI should use
  the verified APK from that directory's Android release output. Use
  `./teststudio.sh --device` or `./teststudio.sh --emulator` to install and
  launch the right build. `--fresh` erases app data and requires an explicit
  request for a fresh install.
- Check behavior through the relevant entry point. For launch changes,
  confirm a cold boot. For UI changes, exercise Android where available. For
  native or protocol changes, check release packaging as well as tests.
  State which device or build checks were blocked. Keep commits scoped and
  keep generated files and local artifacts out of Git.
- Shut down any Android emulator started for the task as soon as its tests
  are done, including when testing is blocked or cancelled. Use
  `adb -s <emulator-serial> emu kill` and verify that the emulator process
  has exited before continuing with other work or reporting completion.
