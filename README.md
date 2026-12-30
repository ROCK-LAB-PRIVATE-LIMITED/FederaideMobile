# FEDERaiDE Mobile

[![CI and release](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/actions/workflows/buildapk.yml/badge.svg?branch=main&event=push)](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/actions/workflows/buildapk.yml) [![Bridge coverage](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/releases/latest/download/ci-bridge-statements.png)](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/actions/workflows/buildapk.yml)

[![Latest release](https://img.shields.io/github/v/release/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile?color=0969da)](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/releases/latest) [![Release downloads](https://img.shields.io/github/downloads/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/total?color=087c76)](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/releases) [![Last commit](https://img.shields.io/github/last-commit/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile)](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/commits/main) [![Stars](https://img.shields.io/github/stars/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile?style=flat)](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/stargazers) [![AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-6d48a8)](LICENSE)

[![Android · ARM64](https://img.shields.io/badge/platforms-Android%20%7C%20ARM64-374151)](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/releases)

Chat with AI agents on Android, give them a workspace, and review their work from your phone. The app includes a file editor, Git, a Termux terminal, and voice input and playback. Agents use the model provider you choose, including compatible servers on your network.

### Starting a chat

Choose **Deep Research**, **Make a game**, **Teach me programming**, or **Teach me FEDERaiDE** to put an editable prompt in the composer. Start a new chat to see new suggestions. Each category has ten ideas. Game prompts default to a touch-friendly HTML, CSS and JavaScript game in one offline file. You can change the engine before sending.

### Steering, Office files and image search

In Settings, **Steer** waits for the current tool or reply. Tap **Send now** or press **Ctrl+S** in the chat input to interrupt and send queued messages. **Immediate** does this automatically. Both hard interrupts stop the active batch and background terminal jobs. Ctrl+S in the IDE still saves your file.

Agents can inspect, create and edit Word, Excel and PowerPoint files in the workspace. For example, ask an agent to center pictures in a DOCX, add figure captions and verify the saved copy. Review each tool’s permissions in the agent editor.

Image search defaults to Openverse. For Google Images, choose it in Settings and configure the SearXNG URL. Check the source licence before reusing images. Use `/limits image_results 3` to request up to three results per search.

[Download the Android APK](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FederaideMobile/releases)

## Start a chat

1. Open **Releases**, download the `FEDERaiDE-v…apk` asset, and open it on your Android phone.
2. Choose a keyring password on first launch. Use it to unlock the app on later visits. You can enable biometric unlock on supported devices.
3. Set up your first agent. Pick a provider and model in **Base URL Preset** and **Model Identifier**. Enter your API key, or choose **ChatGPT (OAuth)** and follow the sign-in prompt. For a server you run yourself, choose **Custom** and enter its endpoint.
4. Tap **Initialize Agent & Start**, then send a message. Type `/` to browse commands.

## Work with agents and teams

- Use the agent picker beside Send to switch agents or add another. Open **Manage Active Agent** in the menu to edit the selected agent. Address an agent with `@Agent`. Use `@@Agent` to request work in parallel.
- Use **Teams** to create or switch workspaces. The menu also lists recent conversations. In an empty chat, use the ghost button to turn on **nomem** before you send.
- Open **Teams** and choose **Permissions** beside a peer of the active team to control which tools, memory and affect it may use for incoming requests. Confirm changes with your master password. You can also use `/dispatch_permissions`.
- Use `/tools` to jump to the active agent’s tool settings. Use `/safe`, `/semi` or `/yolo` to select an operating mode.
- Run `/team workspace whitelist` to view the active team’s Git checkpoint rules. Supply extensions or filenames to replace the list, for example `/team workspace whitelist .go .md Makefile`. Use `/team workspace whitelist reset` to restore defaults.
- Use the mode pill beside Send to control what agents can do. Chats start in **Safe** mode. Raise permissions when you want an agent to make changes or run commands.
- In **Inner Life**, inspect an agent’s mood, drives, and relationships when those features are enabled. Use **MCP Servers** to connect additional tools.
- Hold a tool row to expand one level. Tap it to collapse one level. Consecutive finished calls to the same tool by the same agent show a count and any failures in compact view, including in saved chats.
- With a hardware keyboard, Mobile uses the same function keys as FEDERaiDE. Use **F6** to cycle views and hold **F12** to dictate. The colored indicators beside Send show background contractors and chats. A spinning ring shows running work, and a dashed ring marks queued work or a request waiting for you.

## Search past conversations

Normal chats use the on-device MiniLM L6-v2 embedding model by default. Run
`/download_embedding` to download and prepare it. The app shows progress above
the composer. If an older install has embeddings turned off, run
`/settings embedding_provider local` first.

- Use `/settings embedding_model` to choose another model or enter its ID.
  Online models also use `/settings embedding_provider`, optionally
  `/settings embedding_base_url`, and `/settings embedding_api_key` to open the
  keyring form. Online providers receive the text they embed.
- Run `/reindex_memory` to index saved chats for the active team. Run it again
  to resume, use `/reindex_memory fresh` to rebuild, or use
  `/reindex_memory stop` to pause. Check the index with `/memory`.
- Run `/compress` to shorten the active agent’s conversation context while
  keeping the configured number of recent messages verbatim.

## Open files, run code, and use Git

Use `/limits` in chat to view IDE limits and their defaults. Set `/limits file 16MiB` to raise the 1 MiB file limit, or `/limits file unlimited` to remove it. Bare sizes use KiB. `/limits file reset` restores one setting and `/limits reset` restores all IDE defaults. Settings persist on this installation. Very large files can exhaust available memory.

Use `tabs` for open execution tabs and `runs` for simultaneous runs. Other keys include `lines`, `copy`, `selection_entries`, `csv_rows`, `csv_columns`, `csv_undo`, `csv_paste_chars`, `diff_chars` and `highlight_chars`.

- Open **IDE** from the menu or type `/ide`. Use `/ide path` to open a file or folder directly. Tap a folder to expand it in place, or hold it to browse inside it.
- Edit text in tabs, use **CSV grid** for CSV files, and preview images and PDFs. Select **Run** to save and execute a file in its own terminal tab. Use `/runsettings` to choose the command for a language.
- In the file browser, open **Actions → Git** to inspect changes and diffs, stage files, commit, manage branches, or work with a remote. Use **Actions** to work with selected files and folders or show hidden entries.
- Tap the terminal icon in the top bar to open the Termux shell. Use **Show in chat** to keep the same shell inline. Install the prebuilt Go toolchain with `fpkg install go`. [Toolchain releases](https://github.com/ROCK-LAB-PRIVATE-LIMITED/FedPackages/releases)

## Contractors and scheduled tasks

Open **Contractors** or run `/contractors`. The app looks for harnesses on the bundled Termux `PATH`, including Termux’s package directory and `~/.local/bin`. Install and authenticate the harness in the app terminal. You can also enter an absolute path inside Termux. **Test and save** checks the configured executable and protocol from the chosen folder. After saving, grant the named contractor tool in the agent’s tool settings.

Open **Task schedules** or run `/schedule`. Choose the agent, local time, working folder, and allowed tools. New schedules run once and start with only web search selected. Saving or deleting a schedule requires the keystore password. The scheduler runs while the unlocked app’s bridge is running. Open `/background` to review live sessions and pending approvals or send a message to a running session. Use `/dispatch_permissions` to set the tools, memory, and affect permissions for each sending team.

## Speak and listen

Open **Voice** just above **Global Settings**. The switch beside it pauses speech and dictation and keeps your settings.

- **Speak a draft.** In **Dictation**, choose **VoxFederaide** or **ElevenLabs**, configure the provider, and save. Hold **Send** until the second pulse, speak, and release. Review the text in the composer and tap **Send**.
- **Attach video and audio.** Mobile samples video into PNG frames for vision-capable agents, including when Voice is off. Audio from attachments is transcribed through VoxFederaide only when Voice is on and the agent uses VoxFederaide for dictation.
- **Listen to an agent.** In **Agent speech**, select an agent and a speech provider, then save. Tap the play button beside the agent’s name to hear a reply. You can also enable automatic playback per agent. The app caches up to one complete synthesized reply per agent and speech provider for up to 24 hours.
- **Use ElevenLabs.** Enter the team API key from either Voice tab. Speech and dictation share the key. Leave **Voice ID** blank for automatic selection, or enter the ID of a voice you saved in ElevenLabs. Check the provider’s pricing and usage terms for your account. [ElevenLabs plans](https://elevenlabs.io/pricing)
- **Use a voice server on your network.** Choose VoxFederaide, enter its server URL and account token, and design a new voice with VoxFederaide or select an existing server voice or transcription model. VoxCPM2 can use the agent’s current affect to guide delivery. [Voice server setup](docs/VOICE_SERVERS.md)

## Personalize the app

Tap the sun or moon to switch between light and dark. Hold it to open **Appearance**, where you can change the theme, choose fonts, and adjust rounding and edge fades. Use `/settings language` to choose English, Bengali, or Hindi.

## Your workspace and credentials

The app starts in `~/FederaideDefaultWorkspace` on new installs. Existing teams keep their workspace paths. Their keyring stays under `~/.fedlite`. New installs store settings under `~/.federaide/core`. You can browse an existing `~/FederateWorkspace` in the IDE. The keyring stores credentials locally. When you use a remote chat or voice provider, that provider receives the content needed for the request.

[Build and maintenance guide](docs/DEVELOPMENT.md)


### Active skills and team secrets

Use **/skills** to list the selected agent’s executable skills and passive playbooks. The agent can stage, test, register, and maintain active skills through FEDERaiDE in SEMI-AUTO or FULL-AUTO mode.

Use **/secrets** to add or replace a value by mnemonic, delete one entry, or purge the current team’s entries. Use **%mnemonic%** in skill arguments. FEDERaiDE stores the values in the keyring and redacts them from model requests.

## Release version

Edit the root `VERSION` file to set the app release and its dependencies. Keep the leading `v` on every tag.

```json
{
  "app": "v1.1.72",
  "core": "v3.0.59"
}
```

Expo and CI use `app` for the Android release. The bridge builds against the published `core` tag.
