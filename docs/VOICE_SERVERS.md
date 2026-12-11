# Voice providers

Open **Voice** to configure speech per agent and push-to-talk dictation. Choose
FedVoice or ElevenLabs on each tab.

## FedVoice

Enter the server's base URL, for example `http://192.168.29.236:8080`, and
the account token issued by its operator. Save before listing the server's
voices or transcription models. A blank voice ID uses `shared/<agent>`.
Choose an installed transcription model from the server for dictation.

Prepare reference voices and install models on the FedVoice server. Its
configured TTS backend determines whether it supports affect-guided delivery.
VoxCPM2 supports directions, and Qwen Base uses the voice reference for direct
speech.

## ElevenLabs

The two Voice tabs share the team's encrypted API key. Leave the voice ID
blank to choose an available voice automatically. You can set a specific model
ID or use the defaults.
