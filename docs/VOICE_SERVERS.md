# Voice providers

Open **Voice** to set up per-agent speech and push-to-talk dictation. The
drawer’s voice switch is off on a new installation. You can configure and
preview a voice before turning it on.

## FedVoice

Enter the server URL, username, and API key. The app checks that the key
belongs to the named account when saving the connection. Speech and dictation
share that connection. The default is `http://fedvoice:8080`. You can also
enter `http://fedvoice.local:8080` or another LAN hostname or address.

- Leave the design prompt blank and tap **Preview** to hear the agent’s
  current voice. Enter a prompt and tap **Preview** to generate a voice with
  the server’s VoiceDesign worker.
- Tap **Add WAV** to pick and preview an existing reference recording up to
  2 MiB. Tap **Accept voice** to save a generated or imported voice under
  the agent’s name in your FedVoice account.
- Enable agent speech, automatic read-aloud, voice guidance, and dictation
  as needed. Voice guidance uses the agent’s mood when the server supports
  it. Dictation uses an installed transcription model from the server.

## ElevenLabs

The two Voice tabs share the team's encrypted API key. Leave the voice ID
blank to choose an available voice automatically. You can set a specific model
ID or use the defaults.
