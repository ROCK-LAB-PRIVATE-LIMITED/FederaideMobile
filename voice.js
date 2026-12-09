import React, { useCallback, useEffect, useRef, useState } from 'react';
import { AppState, KeyboardAvoidingView, Linking, PermissionsAndroid, ScrollView, StyleSheet, Switch, Text, TextInput, TouchableOpacity, View } from 'react-native';
import { uiText } from './uiText';

const baseProfile = { provider: '', endpoint: '', model: '', voice: '', description: '', delivery: '', reference: '', reference_text: '', auto: false, affect: true };
const newForm = (config, kind, agent) => ({
  kind, agent, team: config.team, agents: config.agents || [], sharedKey: config.elevenlabs_shared_key,
  profile: { ...baseProfile, ...(kind === 'speech' ? config.speech?.[agent] : config.dictation) },
  originalEndpoint: (kind === 'speech' ? config.speech?.[agent] : config.dictation)?.endpoint || '',
  key: '', clearKey: false,
});

export function useVoice(native, sendRequest, relay) {
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const [download, setDownload] = useState(null);
  const [whisperModels, setWhisperModels] = useState([]);
  const downloadRequest = useRef('');
  const requests = useRef(0);
  const config = useRef(null);
  const enabled = useRef(false);
  const context = useRef({ team: '', session: '' });
  const openRequest = useRef('');
  const saveRequest = useRef('');
  const recording = useRef(null);
  const dictating = useRef(null);
  const dictationError = useRef('');
  const openingMic = useRef(false);
  const playbackEpoch = useRef(0);
  const playbackRequests = useRef(new Map());
  const alive = useRef(true);

  const notice = useCallback((code) => relay({ type: 'voice_notice', text: uiText('mobile_' + code) }), [relay]);
  const publish = useCallback((recordingNow = !!recording.current && !recording.current.starting) => {
    const error = dictationError.current;
    relay({ type: 'voice_state', recording: recordingNow, busy: !!dictating.current,
      text: error ? uiText('mobile_' + error) : recordingNow ? uiText('mobile_voice_recording_now') :
        dictating.current ? uiText('mobile_voice_transcribing') : '', error: !!error,
      speech: enabled.current ? Object.entries(config.current?.speech || {}).filter(([, p]) => p.provider).map(([name]) => name) : [] });
  }, [relay]);
  const close = useCallback(() => {
    openRequest.current = '';
    saveRequest.current = '';
    setBusy(false);
    setForm(null);
  }, []);
  const finishPlayback = useCallback(id => {
    const pending = playbackRequests.current.get(id);
    if (pending) relay({ type: 'voice_playback', id, pending: false });
    playbackRequests.current.delete(id);
    return pending;
  }, [relay]);
  const stopSpeech = useCallback(() => {
    playbackEpoch.current++;
    for (const id of playbackRequests.current.keys()) finishPlayback(id);
    native?.stopVoiceAudio?.().catch(() => {});
  }, [finishPlayback, native]);
  const endDictation = useCallback((request, cancel = false) => {
    if (dictating.current !== request || !request) return;
    dictating.current = null;
    clearTimeout(request.timer);
    if (cancel && request.path) {
      sendRequest({ action: 'voice_transcribe_cancel', call_id: request.id }, undefined, nextID()).catch(() => {});
    }
    if (request.path) native?.deleteVoiceAudio?.(request.path).catch(() => {});
  }, [native, sendRequest]);
  const cancelAudio = useCallback(() => {
    const wasRecording = recording.current;
    recording.current = null;
    endDictation(dictating.current, true);
    dictationError.current = '';
    if (wasRecording && !wasRecording.starting) native?.discardVoiceRecording?.().catch(() => {});
    stopSpeech();
    publish();
  }, [endDictation, native, publish, stopSpeech]);
  const setEnabled = useCallback(value => {
    if (enabled.current === value) {
      publish();
      return;
    }
    enabled.current = value;
    if (value) publish();
    else cancelAudio();
  }, [cancelAudio, publish]);
  const reset = useCallback(() => {
    config.current = null;
    context.current = { team: '', session: '' };
    close();
    cancelAudio();
  }, [close, cancelAudio]);

  useEffect(() => {
    alive.current = true;
    const visibility = AppState.addEventListener('change', state => { if (state === 'background') cancelAudio(); });
    return () => {
      alive.current = false;
      visibility.remove();
      cancelAudio();
    };
  }, [cancelAudio]);

  const nextID = () => 'voice-' + (++requests.current);
  const open = useCallback((kind = 'speech') => {
    const id = nextID();
    openRequest.current = id;
    setBusy(true);
    sendRequest({ action: 'voice_get', operation: kind }, undefined, id).catch(() => {
      if (openRequest.current !== id) return;
      setBusy(false);
      openRequest.current = '';
      notice('voice_failed');
    });
  }, [sendRequest, notice]);

  const speak = useCallback((agent, text, auto = false, bubble) => {
    const profile = config.current?.speech?.[agent];
    if (!enabled.current || !profile?.provider || (auto && !profile.auto) || !text || AppState.currentState !== 'active') return;
    if (recording.current || playbackRequests.current.size >= 4) return;
    text = text.slice(0, 24000);
    if (Array.from(playbackRequests.current.values()).some(item => item.agent === agent && item.text === text)) return;
    const id = nextID();
    playbackRequests.current.set(id, { epoch: playbackEpoch.current, agent, text });
    relay({ type: 'voice_playback', id, agent, text, bubble, pending: true });
    sendRequest({ action: 'voice_speak', name: agent, text: text.slice(0, 24000),
      operation: auto ? 'auto' : 'manual', session_id: context.current.session }, undefined, id).catch(() => {
      if (finishPlayback(id)) notice('voice_failed');
    });
  }, [finishPlayback, relay, sendRequest, notice]);

  const reportDictationError = useCallback(code => {
    dictationError.current = code;
    publish();
  }, [publish]);

  const finishDictation = useCallback(async start => {
    const { scope, provider } = start;
    recording.current = null;
    dictationError.current = '';
    endDictation(dictating.current, true);
    const request = { id: nextID() };
    dictating.current = request;
    request.timer = setTimeout(() => {
      if (dictating.current !== request) return;
      endDictation(request, true);
      reportDictationError('voice_dictation_timeout');
    }, provider === 'whisper' ? 120000 : 90000);
    publish();
    let path;
    let reading = true;
    try {
      try {
        path = await native.stopVoiceRecording();
      } finally {
        if (dictating.current === request) relay({ type: 'voice_haptic', hold: false });
      }
      if (dictating.current !== request || scope !== context.current) {
        await native.deleteVoiceAudio(path);
        return;
      }
      request.path = path;
      reading = false;
      await sendRequest({ action: 'voice_transcribe', source_path: path, session_id: scope.session }, undefined, request.id);
    } catch (_) {
      if (dictating.current !== request) return;
      endDictation(request);
      reportDictationError(reading ? 'voice_recording' : 'voice_dictation_connection');
    }
  }, [endDictation, native, publish, relay, reportDictationError, sendRequest]);

  const dictate = useCallback(async phase => {
    if (!enabled.current) return;
    if (phase !== 'start') {
      const start = recording.current;
      if (!start || start.starting) {
        if (start) start.ended = phase;
        if (phase === 'release') relay({ type: 'voice_haptic', hold: false });
        return;
      }
      if (phase === 'release') await finishDictation(start);
      else {
        recording.current = null;
        publish();
        await native.discardVoiceRecording().catch(() => {});
      }
      return;
    }
    if (recording.current || openingMic.current) return;
    dictationError.current = '';
    const dictation = config.current?.dictation;
    if (dictation?.provider === 'whisper' && !config.current.whisper_models?.some(model => model.id === dictation.model && model.installed)) {
      reportDictationError('voice_whisper_missing');
      open('dictation');
      return;
    }
    if (!dictation?.provider) {
      open('dictation');
      return;
    }
    if (dictation.provider === 'elevenlabs' && !config.current.elevenlabs_shared_key) {
      reportDictationError('voice_unconfigured');
      open('dictation');
      return;
    }
    const start = { scope: context.current, provider: dictation.provider, starting: true };
    recording.current = start;
    openingMic.current = true;
    publish();
    try {
      const permission = await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.RECORD_AUDIO);
      if (recording.current !== start || !alive.current) return;
      if (permission !== PermissionsAndroid.RESULTS.GRANTED) {
        recording.current = null;
        reportDictationError('voice_microphone');
        return;
      }
      if (start.ended) {
        recording.current = null;
        publish();
        return;
      }
      stopSpeech();
      await native.startVoiceRecording();
      if (recording.current !== start || !alive.current || start.ended) {
        if (recording.current === start) recording.current = null;
        await native.discardVoiceRecording();
        publish();
        return;
      }
      start.starting = false;
      relay({ type: 'voice_haptic', hold: true });
      publish(true);
    } catch (_) {
      if (recording.current === start) {
        recording.current = null;
        reportDictationError('voice_recording');
      }
    } finally {
      openingMic.current = false;
    }
  }, [finishDictation, native, open, publish, relay, reportDictationError, stopSpeech]);

  const receive = useCallback((message) => {
    const status = message.status;
    if (status?.team && status.session_id) {
      const previous = context.current;
      if (status.team !== previous.team || status.session_id !== previous.session) {
        context.current = { team: status.team, session: status.session_id };
        cancelAudio();
      }
      if (status.team !== previous.team) {
        close();
        config.current = null;
        publish();
        sendRequest({ action: 'voice_get' }, undefined, nextID()).catch(() => {});
      }
    }
    if (message.type !== 'response' || !message.action?.startsWith('voice_')) return false;
    if (message.action === 'voice_whisper_download') {
      if (downloadRequest.current !== message.id) return true;
      if (message.pending) {
        if (message.total > 0) setDownload({ model: message.model, percent: Math.min(99, Math.floor(message.bytes * 100 / message.total)) });
      } else {
        downloadRequest.current = '';
        setDownload(null);
        if (message.models) {
          if (config.current) config.current.whisper_models = message.models;
          setWhisperModels(message.models);
        }
        if (!message.ok) notice(message.code || 'voice_whisper_download_failed');
      }
      return true;
    }
    if (message.pending) return true;
    switch (message.action) {
      case 'voice_get':
        if (message.ok && message.team === context.current.team) {
          config.current = message;
          setWhisperModels(message.whisper_models || []);
          publish(!!recording.current && !recording.current.starting);
        }
        if (openRequest.current === message.id) {
          openRequest.current = '';
          setBusy(false);
          if (config.current && message.ok && message.team === context.current.team) {
            setForm(newForm(message, message.operation === 'dictation' ? 'dictation' : 'speech', message.active_agent || message.agents?.[0]));
          } else notice(message.code || 'voice_failed');
        }
        break;
      case 'voice_save':
        if (saveRequest.current !== message.id) break;
        saveRequest.current = '';
        setBusy(false);
        if (!message.ok) {
          notice(message.code || 'voice_failed');
          setForm(previous => previous && { ...previous, error: message.code || 'voice_failed' });
          break;
        }
        if (config.current?.team !== message.team) break;
        config.current.elevenlabs_shared_key = message.elevenlabs_shared_key;
        if (message.operation === 'dictation') config.current.dictation = message.profile;
        else config.current.speech[message.agent] = message.profile;
        publish();
        setForm(previous => previous && { ...previous, profile: { ...baseProfile, ...message.profile },
          originalEndpoint: message.profile.endpoint, sharedKey: message.elevenlabs_shared_key, key: '', clearKey: false, error: '', saved: true });
        break;
      case 'voice_speak': {
        const epoch = finishPlayback(message.id)?.epoch;
        const current = epoch === playbackEpoch.current && AppState.currentState === 'active' &&
          !recording.current && (!message.session_id || (message.session_id === context.current.session && message.team === context.current.team));
        for (const path of message.audio_paths || []) {
          const action = current ? native.playVoiceAudio(path) : native.deleteVoiceAudio(path);
          action.catch(() => notice('voice_failed'));
        }
        if (current && !message.ok) notice(message.code || 'voice_failed');
        break;
      }
      case 'voice_transcribe':
        if (dictating.current?.id !== message.id) break;
        endDictation(dictating.current);
        if (!message.ok) reportDictationError(message.code || 'voice_failed');
        else if (!message.transcript) reportDictationError('voice_empty');
        else {
          publish();
          if (message.session_id === context.current.session && message.team === context.current.team) {
            relay({ type: 'voice_transcript', text: message.transcript });
          }
        }
        break;
    }
    return true;
  }, [cancelAudio, close, endDictation, finishPlayback, native, notice, publish, relay, reportDictationError, sendRequest]);

  function select(kind, agent) {
    if (!busy && config.current) setForm(newForm(config.current, kind, agent));
  }
  function save() {
    if (!form || busy) return;
    const id = nextID();
    saveRequest.current = id;
    setBusy(true);
    const { has_key: _masked, ...profile } = form.profile;
    sendRequest({ action: 'voice_save', path: form.team, name: form.agent, operation: form.kind,
      settings: { ...profile, api_key: form.key }, purge: form.clearKey }, undefined, id).catch(() => {
      if (saveRequest.current !== id) return;
      saveRequest.current = '';
      setBusy(false);
      setForm(previous => previous && { ...previous, error: 'voice_failed' });
    });
  }
  function downloadWhisper(model) {
    if (downloadRequest.current) return;
    const id = nextID();
    downloadRequest.current = id;
    setDownload({ model, percent: 0 });
    sendRequest({ action: 'voice_whisper_download', name: model }, undefined, id).catch(() => {
      if (downloadRequest.current !== id) return;
      downloadRequest.current = '';
      setDownload(null);
      notice('voice_whisper_download_failed');
    });
  }
  return { form, setForm, busy, select, save, close, stopSpeech, speak, dictate, receive, open, reset, publish,
    downloadWhisper, download, whisperModels, setEnabled };
}

const providers = [['', 'mobile_voice_off'], ['elevenlabs', 'mobile_voice_elevenlabs'], ['compatible', 'mobile_voice_compatible']];

export function VoicePanel({ voice, colors, radius, haptic }) {
  const { form, setForm, busy, select, save, close, stopSpeech } = voice;
  const [modelMenu, setModelMenu] = useState(false);
  if (!form) return null;
  const { profile, kind } = form;
  const speech = kind === 'speech';
  const llama = profile.provider === 'llama';
  const qwen = profile.provider === 'qwen';
  const qwenGGML = profile.provider === 'qwen_ggml';
  const availableProviders = speech ?
    [...providers, ['qwen_ggml', 'mobile_voice_qwen_ggml'], ['qwen', 'mobile_voice_qwen'],
      ...(llama ? [['llama', 'mobile_voice_llama']] : [])] :
    [...providers, ['whisper', 'mobile_voice_whisper']];
  const whisperModel = voice.whisperModels.find(model => model.id === profile.model);
  const whisper = profile.provider === 'whisper';
  const modelLabel = id => uiText('mobile_voice_whisper_variant', {
    model: uiText('mobile_voice_whisper_' + id.split('.')[0]),
    language: uiText(id.endsWith('.en') ? 'mobile_voice_whisper_english' : 'mobile_voice_whisper_multilingual'),
  });
  const elevenLabs = profile.provider === 'elevenlabs';
  const hasSavedKey = elevenLabs ? !!form.sharedKey : !!profile.has_key &&
    profile.endpoint.trim().replace(/\/+$/, '') === form.originalEndpoint;
  const patch = (name, value) => setForm(previous => ({ ...previous, error: '', saved: false,
    profile: { ...previous.profile, [name]: value } }));
  const changeProvider = provider => {
    setModelMenu(false);
    setForm(previous => previous.profile.provider === provider ? previous :
      { ...previous, key: '', clearKey: false, saved: false, error: '', profile: { ...baseProfile, provider, model: provider === 'whisper' ? 'small.en' : '', auto: previous.profile.auto } });
  };
  const button = (label, onPress, active = false, disabled = busy) => (
    <TouchableOpacity key={label} accessibilityRole="button" accessibilityState={{ selected: active }}
      disabled={disabled} onPressIn={haptic} onPress={onPress}
      style={[styles.button, radius, { opacity: disabled ? .55 : 1, backgroundColor: active ? colors.primary : colors.card }]}>
      <Text style={{ color: active ? colors.onPrimary : colors.fg }}>{label}</Text>
    </TouchableOpacity>
  );
  const field = (label, value, onChangeText, options = {}) => (
    <View style={styles.field}>
      <Text style={{ color: colors.fg }}>{uiText(label)}</Text>
      <TextInput value={value} onChangeText={onChangeText} editable={!busy} autoCapitalize="none" autoCorrect={false}
        accessibilityLabel={uiText(label)} placeholderTextColor={colors.muted}
        style={[styles.input, radius, { color: colors.fg, backgroundColor: colors.card, borderColor: colors.border }]} {...options} />
    </View>
  );
  const toggle = (label, value, onValueChange) => (
    <View style={styles.switchRow}>
      <Text style={{ color: colors.fg, flex: 1 }}>{uiText(label)}</Text>
      <Switch accessibilityLabel={uiText(label)} value={value} disabled={busy}
        trackColor={{ false: colors.border, true: colors.primary }} thumbColor={value ? colors.onPrimary : colors.fg}
        onValueChange={value => { haptic(); onValueChange(value); }} />
    </View>
  );
  return (
    <KeyboardAvoidingView style={[styles.card, radius, { backgroundColor: colors.surface, borderColor: colors.border }]}>
      <Text accessibilityRole="header" style={[styles.title, { color: colors.fg }]}>{uiText('mobile_voice_title')}</Text>
      <View style={styles.row}>
        {button(uiText('mobile_voice_speech'), () => { setModelMenu(false); select('speech', form.agent); }, speech)}
        {button(uiText('mobile_voice_dictation'), () => { setModelMenu(false); select('dictation', form.agent); }, !speech)}
      </View>
      <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={styles.body}>
        {speech && <View style={styles.field}>
          <Text style={{ color: colors.fg }}>{uiText('mobile_voice_agent')}</Text>
          {form.agents.length ? <ScrollView horizontal keyboardShouldPersistTaps="handled" contentContainerStyle={styles.row}>
            {form.agents.map(agent => button(agent, () => select(kind, agent), agent === form.agent))}
          </ScrollView> : <Text style={{ color: colors.muted }}>{uiText('mobile_voice_no_agents')}</Text>}
        </View>}
        <View style={styles.row}>
          {availableProviders.map(([value, label]) => button(uiText(label), () => changeProvider(value), profile.provider === value))}
        </View>
        {whisper && <>
          <Text style={{ color: colors.muted }}>{uiText('mobile_voice_whisper_info')}</Text>
          <View style={styles.field}>
            <Text style={{ color: colors.fg }}>{uiText('mobile_voice_model')}</Text>
            <TouchableOpacity accessibilityRole="button" accessibilityState={{ expanded: modelMenu }}
              onPressIn={haptic} onPress={() => setModelMenu(!modelMenu)} disabled={busy}
              style={[styles.button, styles.modelChoice, radius, { backgroundColor: colors.card }]}>
              <Text style={{ color: colors.fg }}>{modelLabel(profile.model)}</Text>
              <Text accessibilityElementsHidden importantForAccessibility="no" style={{ color: colors.muted }}>▾</Text>
            </TouchableOpacity>
            {modelMenu && <View style={styles.field}>
              {voice.whisperModels.map(model => button(modelLabel(model.id), () => {
                patch('model', model.id);
                setModelMenu(false);
              }, profile.model === model.id))}
            </View>}
          </View>
          {whisperModel && <Text style={{ color: colors.muted }}>{uiText(whisperModel.installed ? 'mobile_voice_whisper_ready' : 'mobile_voice_whisper_size', { size: whisperModel.mb })}</Text>}
          {voice.download && <Text accessibilityLiveRegion="polite" style={{ color: colors.fg }}>
            {uiText('mobile_voice_whisper_progress', { model: modelLabel(voice.download.model), percent: voice.download.percent })}
          </Text>}
          {whisperModel && !whisperModel.installed && button(uiText('mobile_voice_whisper_download'), () => voice.downloadWhisper(profile.model), false, busy || !!voice.download)}
        </>}
        {!!profile.provider && !whisper && <>
          {(profile.provider === 'compatible' || llama || qwen || qwenGGML) && field('mobile_voice_endpoint', profile.endpoint, value => patch('endpoint', value),
            { keyboardType: 'url', placeholder: 'http://192.168.1.2:8080/v1' })}
          {field('mobile_voice_model', profile.model, value => patch('model', value), {
            placeholder: profile.provider === 'elevenlabs' ? (speech ? 'eleven_v4_turbo' : 'scribe_v2') :
              qwenGGML ? 'qwen3-tts-voicedesign' :
                qwen ? (profile.voice ? 'Qwen/Qwen3-TTS-12Hz-1.7B-CustomVoice' : 'Qwen/Qwen3-TTS-12Hz-1.7B-VoiceDesign') : (speech ? 'tts' : 'whisper-1'),
          })}
          {speech && !llama && !qwenGGML && field(profile.provider === 'elevenlabs' ? 'mobile_voice_eleven_id' : 'mobile_voice_id', profile.voice, value => patch('voice', value), {
            placeholder: uiText(profile.provider === 'elevenlabs' ? 'mobile_voice_automatic' : qwen ? 'mobile_voice_qwen_voice_hint' : 'mobile_voice_server_default'),
          })}
          {(qwen || qwenGGML) && <>
            {field('mobile_voice_description', profile.description, value => patch('description', value),
              { multiline: true, maxLength: 500, placeholder: uiText('mobile_voice_description_example') })}
            {field('mobile_voice_delivery', profile.delivery, value => patch('delivery', value),
              { multiline: true, maxLength: 300, placeholder: uiText('mobile_voice_delivery_example') })}
          </>}
          {llama && <>
            {field('mobile_voice_reference', profile.reference, value => patch('reference', value), { placeholder: 'voices/reader.wav' })}
            {!!profile.reference && field('mobile_voice_reference_text', profile.reference_text, value => patch('reference_text', value), { multiline: true, maxLength: 500 })}
          </>}
          {field(elevenLabs ? 'mobile_voice_team_key' : 'mobile_voice_key', form.key, key => setForm(previous => ({ ...previous, key, clearKey: false, error: '', saved: false })),
            { secureTextEntry: true, autoComplete: 'off', placeholder: hasSavedKey ? uiText('mobile_voice_key_saved') : '' })}
          {hasSavedKey && !form.key && toggle(elevenLabs ? 'mobile_voice_clear_team_key' : 'mobile_voice_clear_key', form.clearKey,
            clearKey => setForm(previous => ({ ...previous, clearKey, saved: false })))}
          {speech && toggle('mobile_voice_auto', !!profile.auto, value => patch('auto', value))}
          {speech && !llama && toggle(qwen || qwenGGML ? 'mobile_voice_mood_delivery' : 'mobile_voice_affect',
            !!profile.affect, value => patch('affect', value))}
          {profile.provider === 'elevenlabs' && <>
            <Text style={{ color: colors.muted }}>{uiText('mobile_voice_eleven_info')}</Text>
            {speech && button(uiText('mobile_voice_design'), () => Linking.openURL('https://elevenlabs.io/app/voice-lab').catch(() => {}))}
          </>}
          {(llama || qwen || qwenGGML) && <Text style={{ color: colors.muted }}>
            {uiText(qwenGGML ? 'mobile_voice_qwen_ggml_info' : llama ? 'mobile_voice_llama_info' : 'mobile_voice_qwen_info')}
          </Text>}
          {profile.provider === 'compatible' && <Text style={{ color: colors.muted }}>{uiText('mobile_voice_compatible_info')}</Text>}
        </>}
        {!!form.error && <Text accessibilityRole="alert" style={{ color: colors.error }}>{uiText('mobile_' + form.error)}</Text>}
        {!!form.saved && <Text style={{ color: colors.fg }}>{uiText('mobile_voice_saved')}</Text>}
      </ScrollView>
      <View style={styles.row}>
        {button(uiText('mobile_ide_save'), save, true, busy || (speech && !form.agent))}
        {button(uiText('mobile_voice_stop'), stopSpeech, false, false)}
        {button(uiText('mobile_close'), () => { setModelMenu(false); close(); }, false, busy)}
      </View>
    </KeyboardAvoidingView>
  );
}

const styles = StyleSheet.create({
  card: { width: '92%', maxHeight: '85%', padding: 16, gap: 12, borderWidth: 1 },
  title: { fontSize: 22, fontWeight: '600' },
  body: { gap: 12, paddingVertical: 4 },
  field: { gap: 5 },
  row: { flexDirection: 'row', flexWrap: 'wrap', gap: 8 },
  button: { paddingHorizontal: 12, minHeight: 42, justifyContent: 'center' },
  modelChoice: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
  input: { paddingHorizontal: 10, minHeight: 44, borderWidth: 1 },
  switchRow: { flexDirection: 'row', alignItems: 'center', gap: 8 },
});
