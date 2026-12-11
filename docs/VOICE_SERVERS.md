# Voice providers

Open **Voice** to set up per-agent speech and push-to-talk dictation. Choose
FedVoice or ElevenLabs on each tab.

## FedVoice

Enter the server URL and the account token issued by its operator. The default
is `http://fedvoice:8080`. The client can use the `fedvoice.local` mDNS alias
when the short name has no DNS record. You can also enter a different LAN
hostname or a private address. For a private HTTPS certificate, put the public
PEM certificate in the IDE workspace and enter its path in the Voice modal.

- List the server's voices or transcription models from the relevant tab.
  Install models on the server, then select an available transcription model
  for dictation. A blank speech voice ID uses `shared/<agent>`.
- Preview an existing voice with your own sample text. When VoxCPM2 is active,
  you can enter directions for the preview and enable **Voice guidance** for
  replies based on the agent's current mood.
- Under **Voice design and references**, give the private voice an ID, enter
  sample text, and describe the new voice. Generate the preview, replay it,
  and accept it when you are happy with it. The server needs its VoiceDesign
  worker configured to generate a new voice.
- To use a recorded reference, enter the path to a WAV file of up to 2 MiB in
  the workspace and optionally enter the words spoken in it. Preview, then
  accept the reference. An accepted voice is private to your FedVoice account.
  Save the agent settings to use it.

## ElevenLabs

The two Voice tabs share the team's encrypted API key. Leave the voice ID
blank to choose an available voice automatically. You can set a specific model
ID or use the defaults.
