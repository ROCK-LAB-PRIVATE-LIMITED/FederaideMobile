import React, { useCallback, useEffect, useRef, useState } from 'react';
import { AppState, KeyboardAvoidingView, Linking, PermissionsAndroid, ScrollView, StyleSheet, Switch, Text, TextInput, TouchableOpacity, View } from 'react-native';
import { uiText } from './uiText';
import { useLiveVoice, LiveVoiceControls } from './voiceLive';

const baseProfile = { provider: '', endpoint: '', model: '', voice: '', auto: false, affect: true };
const newForm = (config, kind, agent) => ({
  kind, agent, team: config.team, agents: config.agents || [],
  profile: { ...baseProfile, ...(kind === 'speech' ? config.speech?.[agent] : config.dictation) },
  originalEndpoint: (kind === 'speech' ? config.speech?.[agent] : config.dictation)?.endpoint || '',
  key: '', clearKey: false,
});

export function useVoice(native, sendRequest, relay, emitter) {
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const requests = useRef(0);
  const config = useRef(null);
  const context = useRef({ team: '', session: '' });
  const live = useLiveVoice(native, emitter, sendRequest, context);
  const { stop: stopLive, receive: receiveLive, isActive: isLiveActive } = live;
  const openRequest = useRef('');
  const saveRequest = useRef('');
  const recording = useRef(null);
  const dictating = useRef('');
  const dictationPath = useRef('');
  const playbackEpoch = useRef(0);
  const playbackRequests = useRef(new Map());
  const alive = useRef(true);

  const notice = useCallback((code) => relay({ type: 'voice_notice', text: uiText('mobile_' + code) }), [relay]);
  const publish = useCallback((recordingNow = !!recording.current && !recording.current.starting) => {
    relay({ type: 'voice_state', recording: recordingNow, busy: !!dictating.current,
      speech: Object.entries(config.current?.speech || {}).filter(([, p]) => p.provider).map(([name]) => name) });
  }, [relay]);
  const close = useCallback(() => {
    stopLive();
    openRequest.current = '';
    saveRequest.current = '';
    setBusy(false);
    setForm(null);
  }, [stopLive]);
  const stopSpeech = useCallback(() => {
    playbackEpoch.current++;
    playbackRequests.current.clear();
    native?.stopVoiceAudio?.().catch(() => {});
  }, [native]);
  const cancelAudio = useCallback(() => {
    stopLive();
    const wasRecording = recording.current;
    recording.current = null;
    dictating.current = '';
    if (wasRecording) native?.discardVoiceRecording?.().catch(() => {});
    if (dictationPath.current) native?.deleteVoiceAudio?.(dictationPath.current).catch(() => {});
    dictationPath.current = '';
    stopSpeech();
    publish();
  }, [native, publish, stopSpeech, stopLive]);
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

  const speak = useCallback((agent, text, auto = false) => {
    const profile = config.current?.speech?.[agent];
    if (!profile?.provider || (auto && !profile.auto) || !text || AppState.currentState !== 'active') return;
    if (recording.current || isLiveActive() || playbackRequests.current.size >= 4) return;
    const id = nextID();
    playbackRequests.current.set(id, playbackEpoch.current);
    sendRequest({ action: 'voice_speak', name: agent, text: text.slice(0, 24000),
      operation: auto ? 'auto' : 'manual', session_id: context.current.session }, undefined, id).catch(() => {
      if (playbackRequests.current.delete(id)) notice('voice_failed');
    });
  }, [sendRequest, notice, isLiveActive]);

  const dictate = useCallback(async () => {
    if (dictating.current || recording.current?.starting || isLiveActive()) return;
    if (!config.current?.dictation?.provider) {
      open('dictation');
      return;
    }
    if (recording.current) {
      const scope = recording.current.scope;
      recording.current = null;
      const id = nextID();
      dictating.current = id;
      publish();
      let path;
      try {
        path = await native.stopVoiceRecording();
        if (dictating.current !== id || scope !== context.current) {
          await native.deleteVoiceAudio(path);
          return;
        }
        dictationPath.current = path;
        await sendRequest({ action: 'voice_transcribe', source_path: path, session_id: scope.session }, undefined, id);
      } catch (_) {
        if (path) native.deleteVoiceAudio(path).catch(() => {});
        if (dictating.current !== id) return;
        dictating.current = '';
        dictationPath.current = '';
        publish();
        notice('voice_recording');
      }
      return;
    }
    const start = { scope: context.current, starting: true };
    recording.current = start;
    try {
      const permission = await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.RECORD_AUDIO);
      if (recording.current !== start || !alive.current) return;
      if (permission !== PermissionsAndroid.RESULTS.GRANTED) {
        recording.current = null;
        notice('voice_microphone');
        return;
      }
      stopSpeech();
      await native.startVoiceRecording();
      if (recording.current !== start || !alive.current) {
        await native.discardVoiceRecording();
        return;
      }
      start.starting = false;
      publish(true);
    } catch (_) {
      if (recording.current === start) {
        recording.current = null;
        publish();
        notice('voice_recording');
      }
    }
  }, [native, open, publish, sendRequest, notice, stopSpeech, isLiveActive]);

  const receive = useCallback((message) => {
    if (receiveLive(message)) return true;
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
        if (message.operation === 'dictation') config.current.dictation = message.profile;
        else config.current.speech[message.agent] = message.profile;
        publish();
        setForm(previous => previous && { ...previous, profile: { ...baseProfile, ...message.profile },
          originalEndpoint: message.profile.endpoint, key: '', clearKey: false, error: '', saved: true });
        break;
      case 'voice_speak': {
        const epoch = playbackRequests.current.get(message.id);
        playbackRequests.current.delete(message.id);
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
        if (dictating.current !== message.id) break;
        dictating.current = '';
        if (dictationPath.current) native.deleteVoiceAudio(dictationPath.current).catch(() => {});
        dictationPath.current = '';
        publish();
        if (!message.ok) notice(message.code || 'voice_failed');
        else if (!message.transcript) notice('voice_empty');
        else if (message.session_id === context.current.session && message.team === context.current.team) {
          relay({ type: 'voice_transcript', text: message.transcript });
        }
        break;
    }
    return true;
  }, [cancelAudio, close, native, notice, publish, relay, sendRequest, receiveLive]);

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
  return { form, setForm, busy, select, save, close, stopSpeech, speak, dictate, receive, open, reset, publish,
    live, cancelAudio };
}

const providers = [['', 'mobile_voice_off'], ['elevenlabs', 'mobile_voice_elevenlabs'], ['compatible', 'mobile_voice_compatible']];

export function VoicePanel({ voice, colors, radius, haptic }) {
  const { form, setForm, busy, select, save, close, stopSpeech, live } = voice;
  const [liveOpen, setLiveOpen] = useState(false);
  useEffect(() => { if (!form) setLiveOpen(false); }, [form]);
  if (!form) return null;
  const { profile, kind } = form;
  const speech = kind === 'speech';
  const hasSavedKey = profile.has_key && profile.endpoint.trim().replace(/\/+$/, '') === form.originalEndpoint;
  const patch = (name, value) => setForm(previous => ({ ...previous, error: '', saved: false,
    profile: { ...previous.profile, [name]: value } }));
  const changeProvider = provider => setForm(previous => previous.profile.provider === provider ? previous :
    { ...previous, key: '', clearKey: false, saved: false, error: '', profile: { ...baseProfile, provider, auto: previous.profile.auto } });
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
        {button(uiText('mobile_voice_speech'), () => { live.stop(); setLiveOpen(false); select('speech', form.agent); }, speech && !liveOpen)}
        {button(uiText('mobile_voice_dictation'), () => { live.stop(); setLiveOpen(false); select('dictation', form.agent); }, !speech && !liveOpen)}
        {button(uiText('mobile_voice_live'), () => {
          if (liveOpen) return;
          setLiveOpen(true);
          live.load();
        }, liveOpen)}
      </View>
      <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={styles.body}>
        {liveOpen ? <LiveVoiceControls live={{ ...live, start: () => { voice.cancelAudio(); live.start(); } }}
          colors={colors} radius={radius} haptic={haptic} /> : <>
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
          {profile.provider === 'compatible' && field('mobile_voice_endpoint', profile.endpoint, value => patch('endpoint', value),
            { keyboardType: 'url', placeholder: 'http://192.168.1.2:8080/v1' })}
          {field('mobile_voice_model', profile.model, value => patch('model', value), {
            placeholder: profile.provider === 'elevenlabs' ? (speech ? 'eleven_flash_v2_5' : 'scribe_v2') : (speech ? 'tts' : 'whisper-1'),
          })}
          {speech && field(profile.provider === 'elevenlabs' ? 'mobile_voice_eleven_id' : 'mobile_voice_id', profile.voice, value => patch('voice', value), {
            placeholder: uiText(profile.provider === 'elevenlabs' ? 'mobile_voice_automatic' : 'mobile_voice_server_default'),
          })}
          {field('mobile_voice_key', form.key, key => setForm(previous => ({ ...previous, key, clearKey: false, error: '', saved: false })),
            { secureTextEntry: true, autoComplete: 'off', placeholder: hasSavedKey ? uiText('mobile_voice_key_saved') : '' })}
          {hasSavedKey && !form.key && toggle('mobile_voice_clear_key', form.clearKey,
            clearKey => setForm(previous => ({ ...previous, clearKey, saved: false })))}
          {speech && toggle('mobile_voice_auto', !!profile.auto, value => patch('auto', value))}
          {speech && toggle('mobile_voice_affect', !!profile.affect, value => patch('affect', value))}
          {profile.provider === 'elevenlabs' && <>
            <Text style={{ color: colors.muted }}>{uiText('mobile_voice_eleven_info')}</Text>
            {speech && button(uiText('mobile_voice_design'), () => Linking.openURL('https://elevenlabs.io/app/voice-lab').catch(() => {}))}
          </>}
          {profile.provider === 'compatible' && <Text style={{ color: colors.muted }}>{uiText('mobile_voice_compatible_info')}</Text>}
        </>}
        {!!form.error && <Text accessibilityRole="alert" style={{ color: colors.error }}>{uiText('mobile_' + form.error)}</Text>}
        {!!form.saved && <Text style={{ color: colors.fg }}>{uiText('mobile_voice_saved')}</Text>}
        </>}
      </ScrollView>
      <View style={styles.row}>
        {!liveOpen && button(uiText('mobile_ide_save'), save, true, busy || (speech && !form.agent))}
        {!liveOpen && button(uiText('mobile_voice_stop'), stopSpeech, false, false)}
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
