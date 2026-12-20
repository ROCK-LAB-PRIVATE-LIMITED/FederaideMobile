# Voice providers

Open **Voice** to set up per-agent speech and push-to-talk dictation. The
drawer’s voice switch is off on a new installation. You can configure and
preview a voice before turning it on.

Use the agent dropdown at the top of **Voice** to load that agent’s
settings. In **Dictation**, select **Off**, **ElevenLabs**, or **VoxFederaide** and
save. The hold-to-talk button uses the current chat agent’s saved provider.
Agents without a choice inherit the previous team dictation setting.

## VoxFederaide

Enter the server URL, username, and API key. The app checks that the key
belongs to the named account when saving the connection. Each agent’s speech
connection has its own server, username, and API key. Dictation has its own
connection settings. The default is `http://voxfederaide:8080`. You can also
enter `http://voxfederaide.local:8080` or another LAN hostname or address.

- Leave the design prompt blank and tap **Preview** to hear the agent’s
  current voice. Enter a prompt and tap **Preview** to generate a voice with
  the server’s VoiceDesign worker.
- Tap **Add WAV** to pick and preview an existing reference recording up to
  2 MiB. Tap **Accept voice** to save a generated or imported voice under
  the agent’s name in your VoxFederaide account.
- Enable agent speech, automatic read-aloud, and voice guidance as needed.
  Voice guidance uses the agent’s mood when the server supports it. VoxFederaide
  dictation uses an installed transcription model from the server.

## ElevenLabs

Each agent has a speech API key and HTTPS endpoint. The default endpoint is
`https://api.elevenlabs.io`. Dictation uses the team’s encrypted ElevenLabs key.
Leave the voice ID blank to choose an available voice automatically. You can
set a specific model ID or use the defaults.
