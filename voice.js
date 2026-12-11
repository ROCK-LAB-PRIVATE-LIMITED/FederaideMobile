import React, { useCallback, useEffect, useRef, useState } from 'react';
import { AppState, KeyboardAvoidingView, Linking, PermissionsAndroid, ScrollView, StyleSheet, Switch, Text, TextInput, TouchableOpacity, View } from 'react-native';
import { uiText } from './uiText';

const baseProfile = { provider: '', endpoint: '', model: '', voice: '', auto: false, affect: true };
const newForm = (config, kind, agent) => ({
  kind, agent, team: config.team, agents: config.agents || [], sharedKey: config.elevenlabs_shared_key,
  profile: { ...baseProfile, ...(kind === 'speech' ? config.speech?.[agent] : config.dictation) },
  originalEndpoint: (kind === 'speech' ? config.speech?.[agent] : config.dictation)?.endpoint || '',
  key: '', clearKey: false,
});

export function useVoice(native, sendRequest, relay) {
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const [catalog, setCatalog] = useState(null);
  const catalogRequest = useRef('');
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
    catalogRequest.current = '';
    setCatalog(null);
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
    const { scope } = start;
    recording.current = null;
    dictationError.current = '';
    endDictation(dictating.current, true);
    const request = { id: nextID() };
    dictating.current = request;
    request.timer = setTimeout(() => {
      if (dictating.current !== request) return;
      endDictation(request, true);
      reportDictationError('voice_dictation_timeout');
    }, 90000);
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
    if (!dictation?.provider) {
      open('dictation');
      return;
    }
    if (!dictation.has_key) {
      reportDictationError('voice_unconfigured');
      open('dictation');
      return;
    }
    const start = { scope: context.current, starting: true };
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
    if (message.pending) return true;
    switch (message.action) {
      case 'voice_models':
        if (catalogRequest.current !== message.id) break;
        catalogRequest.current = '';
        setBusy(false);
        if (message.ok) setCatalog({ voices: message.voices || [], models: message.models || [] });
        else setForm(previous => previous && { ...previous, error: message.code || 'voice_failed' });
        break;
      case 'voice_get':
        if (message.ok && message.team === context.current.team) {
          config.current = message;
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
    if (!busy && config.current) {
      setCatalog(null);
      setForm(newForm(config.current, kind, agent));
    }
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
  function listServerModels() {
    if (!form || busy) return;
    const id = nextID();
    catalogRequest.current = id;
    setBusy(true);
    setCatalog(null);
    sendRequest({ action: 'voice_models', name: form.agent, operation: form.kind }, undefined, id).catch(() => {
      if (catalogRequest.current !== id) return;
      catalogRequest.current = '';
      setBusy(false);
      notice('voice_failed');
    });
  }
  return { form, setForm, busy, select, save, close, stopSpeech, speak, dictate, receive, open, reset, publish,
    catalog, listServerModels, setEnabled };
}

const providers = [['', 'mobile_voice_off'], ['fedvoice', 'mobile_voice_fedvoice'], ['elevenlabs', 'mobile_voice_elevenlabs']];

export function VoicePanel({ voice, colors, radius, haptic }) {
  const { form, setForm, busy, select, save, close, stopSpeech } = voice;
  if (!form) return null;
  const { profile, kind } = form;
  const speech = kind === 'speech';
  const elevenLabs = profile.provider === 'elevenlabs';
  const fedVoice = profile.provider === 'fedvoice';
  const hasSavedKey = elevenLabs ? !!form.sharedKey : !!profile.has_key &&
    profile.endpoint.trim().replace(/\/+$/, '') === form.originalEndpoint;
  const patch = (name, value) => setForm(previous => ({ ...previous, error: '', saved: false,
    profile: { ...previous.profile, [name]: value } }));
  const changeProvider = provider => {
    setForm(previous => previous.profile.provider === provider ? previous :
      { ...previous, key: '', clearKey: false, saved: false, error: '', profile: { ...baseProfile, provider, auto: previous.profile.auto } });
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
        {button(uiText('mobile_voice_speech'), () => select('speech', form.agent), speech)}
        {button(uiText('mobile_voice_dictation'), () => select('dictation', form.agent), !speech)}
      </View>
      <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={styles.body}>
        {speech && <View style={styles.field}>
          <Text style={{ color: colors.fg }}>{uiText('mobile_voice_agent')}</Text>
          {form.agents.length ? <ScrollView horizontal keyboardShouldPersistTaps="handled" contentContainerStyle={styles.row}>
            {form.agents.map(agent => button(agent, () => select(kind, agent), agent === form.agent))}
          </ScrollView> : <Text style={{ color: colors.muted }}>{uiText('mobile_voice_no_agents')}</Text>}
        </View>}
        <View style={styles.row}>
          {providers.map(([value, label]) => button(uiText(label), () => changeProvider(value), profile.provider === value))}
        </View>
        {!!profile.provider && <>
          {fedVoice && field('mobile_voice_endpoint', profile.endpoint, value => patch('endpoint', value),
            { keyboardType: 'url', placeholder: 'http://192.168.29.236:8080' })}
          {(!speech || elevenLabs) && field('mobile_voice_model', profile.model, value => patch('model', value), {
            placeholder: elevenLabs ? (speech ? 'eleven_v4_turbo' : 'scribe_v2') : 'small',
          })}
          {speech && field(elevenLabs ? 'mobile_voice_eleven_id' : 'mobile_voice_id', profile.voice, value => patch('voice', value), {
            placeholder: uiText(elevenLabs ? 'mobile_voice_automatic' : 'mobile_voice_server_default'),
          })}
          {fedVoice && hasSavedKey && button(uiText(speech ? 'mobile_voice_list_fedvoice_voices' : 'mobile_voice_list_fedvoice_models'), voice.listServerModels)}
          {fedVoice && hasSavedKey && voice.catalog && <View style={styles.row}>
            {speech ? voice.catalog.voices.map(id => button(id, () => patch('voice', id), id === profile.voice))
              : voice.catalog.models.map(model => button(model.name || model.id, () => patch('model', model.id), model.id === profile.model))}
          </View>}
          {field(elevenLabs ? 'mobile_voice_team_key' : 'mobile_voice_key', form.key, key => setForm(previous => ({ ...previous, key, clearKey: false, error: '', saved: false })),
            { secureTextEntry: true, autoComplete: 'off', placeholder: hasSavedKey ? uiText('mobile_voice_key_saved') : '' })}
          {hasSavedKey && !form.key && toggle(elevenLabs ? 'mobile_voice_clear_team_key' : 'mobile_voice_clear_key', form.clearKey,
            clearKey => setForm(previous => ({ ...previous, clearKey, saved: false })))}
          {speech && toggle('mobile_voice_auto', !!profile.auto, value => patch('auto', value))}
          {speech && toggle(fedVoice ? 'mobile_voice_mood_delivery' : 'mobile_voice_affect',
            !!profile.affect, value => patch('affect', value))}
          {elevenLabs && <>
            <Text style={{ color: colors.muted }}>{uiText('mobile_voice_eleven_info')}</Text>
            {speech && button(uiText('mobile_voice_design'), () => Linking.openURL('https://elevenlabs.io/app/voice-lab').catch(() => {}))}
          </>}
          {fedVoice && <Text style={{ color: colors.muted }}>{uiText('mobile_voice_fedvoice_info')}</Text>}
        </>}
        {!!form.error && <Text accessibilityRole="alert" style={{ color: colors.error }}>{uiText('mobile_' + form.error)}</Text>}
        {!!form.saved && <Text style={{ color: colors.fg }}>{uiText('mobile_voice_saved')}</Text>}
      </ScrollView>
      <View style={styles.row}>
        {button(uiText('mobile_ide_save'), save, true, busy || (speech && !form.agent))}
        {button(uiText('mobile_voice_stop'), stopSpeech, false, false)}
        {button(uiText('mobile_close'), close, false, busy)}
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
  input: { paddingHorizontal: 10, minHeight: 44, borderWidth: 1 },
  switchRow: { flexDirection: 'row', alignItems: 'center', gap: 8 },
});
