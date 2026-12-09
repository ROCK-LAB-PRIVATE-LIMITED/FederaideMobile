# Connect a voice server

In the chat drawer, open **Voice**. Configure **Agent speech** and **Dictation** separately. You can use a server on your network for either one.

## Compatible speech or transcription servers

Select **Compatible server**, enter the base URL and model ID, and save. For example, enter `http://192.168.1.2:8080/v1` with your server’s LAN address. Choose a server that supports the speech or transcription endpoint you need. If the server uses an API key, use HTTPS. For speech, enter a voice name or ID when the server requires one.

## Qwen3-TTS VoiceDesign

Select **Qwen3-TTS VoiceDesign (GGML)** under **Agent speech** to use a native `qwentts.cpp` server. Download the 1.7B VoiceDesign talker and matching codec for your server. [Qwen3-TTS GGUF models](https://huggingface.co/Serveurperso/Qwen3-TTS-GGUF)

Start your server on its LAN address. Replace the address below with your own. [qwentts.cpp setup](https://github.com/ServeurpersoCom/qwentts.cpp)

```sh
./build/tts-server \
  --model models/qwen-talker-1.7b-voicedesign-Q8_0.gguf \
  --codec models/qwen-tokenizer-12hz-Q8_0.gguf \
  --host 192.168.1.2 --port 8080 --alias qwen3-tts-voicedesign
```

1. In Voice, enter your server URL. The app’s default model name matches the alias in the example.
2. Select an agent and enter a **Voice description**, such as “a warm alto with clear diction.”
3. Add a **Delivery instruction** for a persistent style. Turn on **Follow agent mood** to include the agent’s current emotion when speech is generated.
4. Save, then use the play button beside the agent’s reply.

Choose **Qwen3-TTS compatible API** for a server that uses the `task_type` option. Leave the voice name blank with VoiceDesign. For a CustomVoice checkpoint, enter a named speaker and use delivery instructions if the model supports them.

Mainline llama.cpp’s Qwen3-TTS integration uses the Base model, and its speech endpoint ignores voice instructions. Use a VoiceDesign-capable server for instruction-based profiles. Existing llama.cpp Base profiles can still be edited. [llama.cpp Qwen3-TTS setup](https://github.com/ggml-org/llama.cpp/blob/master/docs/multimodal/tts.md#qwen3-tts) · [llama-server speech API](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md#post-v1audiospeech-openai-compatible-speech-api)
