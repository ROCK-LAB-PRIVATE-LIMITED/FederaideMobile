import React, { useCallback, useEffect, useRef, useState } from 'react';
import { AppState, PermissionsAndroid, StyleSheet, Switch, Text, TextInput, TouchableOpacity, View } from 'react-native';
import { uiText } from './uiText';

const emptyProfile = { endpoint: '', protocol: 'realtime', model: '', instructions: '', reference: '', api_key: '', clearKey: false };

export function useLiveVoice(native, emitter, sendRequest, context) {
  const [profile, setProfile] = useState(emptyProfile);
  const [phase, setPhase] = useState('');
  const [ready, setReady] = useState(false);
  const [error, setError] = useState('');
  const [transcript, setTranscript] = useState('');
  const active = useRef('');
  const sequence = useRef(0);
  const settingsRequest = useRef('');
  const savedEndpoint = useRef('');
  const nextId = () => 'live-voice-' + (++sequence.current);
  const isActive = useCallback(() => !!active.current, []);

  const stop = useCallback((code = '') => {
    const id = active.current;
    active.current = '';
    setPhase('');
    if (code) setError(code);
    if (!id) return;
    native.stopVoiceLiveAudio(id).catch(() => {});
    sendRequest({ action: 'voice_live_stop', value: id }).catch(() => {});
  }, [native, sendRequest]);

  useEffect(() => {
    const frame = emitter?.addListener('onVoiceLiveFrame', ({ id, data }) => {
      if (active.current === id) {
        sendRequest({ action: 'voice_live_frame', value: id, data }).catch(() => stop('voice_network'));
      }
    });
    const failed = emitter?.addListener('onVoiceLiveAudioError', ({ id }) => {
      if (active.current === id) stop('voice_recording');
    });
    return () => { frame?.remove(); failed?.remove(); stop(); };
  }, [emitter, sendRequest, stop]);

  const receive = useCallback((message) => {
    if (message.type === 'response') {
      if (!message.action?.startsWith('voice_live_')) return false;
      if (message.action === 'voice_live_get' || message.action === 'voice_live_save') {
        if (settingsRequest.current !== message.id) return true;
        settingsRequest.current = '';
        setPhase('');
        if (message.ok && message.team === context.current.team) {
          const saved = message.profile;
          savedEndpoint.current = saved.endpoint;
          setProfile({ ...emptyProfile, ...saved, protocol: saved.protocol || 'realtime' });
          setReady(!!saved.endpoint);
        } else {
          setError(message.code || 'voice_context_changed');
        }
      } else if (!message.ok && message.value === active.current) {
        stop(message.code || 'voice_failed');
      }
      return true;
    }
    if (!message.type?.startsWith('voice_live_')) return false;
    if (message.value !== active.current) return true;
    const id = message.value;
    switch (message.type) {
      case 'voice_live_ready':
        if (AppState.currentState !== 'active') { stop(); break; }
        native.startVoiceLiveAudio(id, message.input_rate, message.output_rate, message.frame_samples).then(() => {
          if (active.current === id) setPhase('active');
          else native.stopVoiceLiveAudio(id).catch(() => {});
        }).catch(() => { if (active.current === id) stop('voice_recording'); });
        break;
      case 'voice_live_audio':
        native.playVoiceLiveFrame(id, message.data).catch(() => { if (active.current === id) stop('voice_failed'); });
        break;
      case 'voice_live_flush':
        native.flushVoiceLiveAudio(id).catch(() => {});
        break;
      case 'voice_live_text':
        if (typeof message.text === 'string') setTranscript(old => (old + message.text).slice(-5000));
        break;
      case 'voice_live_closed':
      case 'voice_live_error':
        stop(message.code || '');
        break;
    }
    return true;
  }, [context, native, stop]);

  function edit(patch) {
    setReady(false);
    setError('');
    setProfile(previous => ({ ...previous, ...patch }));
  }

  function settings(action) {
    const id = nextId();
    settingsRequest.current = id;
    const save = action === 'voice_live_save';
    if (!save) {
      setProfile(emptyProfile);
      setReady(false);
      setTranscript('');
    }
    setError('');
    setPhase(save ? 'saving' : 'loading');
    const fields = save ? { path: context.current.team, settings: profile, purge: profile.clearKey } : {};
    sendRequest({ action, ...fields }, undefined, id).catch(() => {
      if (settingsRequest.current !== id) return;
      settingsRequest.current = '';
      setPhase('');
      setError('voice_failed');
    });
  }

  async function start() {
    if (!ready || active.current || AppState.currentState !== 'active') return;
    const id = nextId();
    const scope = context.current;
    active.current = id;
    setError('');
    setTranscript('');
    setPhase('connecting');
    try {
      const permission = await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.RECORD_AUDIO);
      if (active.current !== id) return;
      if (permission !== PermissionsAndroid.RESULTS.GRANTED) { stop('voice_microphone'); return; }
      if (scope !== context.current) { stop('voice_context_changed'); return; }
      await sendRequest({ action: 'voice_live_start', session_id: scope.session, path: scope.team, value: id }, undefined, id);
    } catch (_) {
      if (active.current === id) stop('voice_failed');
    }
  }

  return { profile, savedEndpoint: savedEndpoint.current, ready, phase, error, transcript, edit, receive, start, stop, isActive,
    load: () => settings('voice_live_get'), save: () => settings('voice_live_save') };
}

const modes = [['realtime', 'mobile_voice_live_realtime'], ['haru', 'mobile_voice_live_haru'], ['nemotron', 'mobile_voice_live_nemotron']];

export function LiveVoiceControls({ live, colors, radius, haptic }) {
  const { profile, phase, error, ready, transcript, edit } = live;
  const locked = !!phase;
  const savedKey = profile.has_key && profile.endpoint === live.savedEndpoint;
  const field = (key, label, options = {}) => (
    <View style={styles.field}>
      <Text style={{ color: colors.fg }}>{uiText(label)}</Text>
      <TextInput value={profile[key]} onChangeText={value => edit({ [key]: value })} editable={!locked}
        accessibilityLabel={uiText(label)} autoCapitalize="none" autoCorrect={false} placeholderTextColor={colors.muted}
        style={[styles.input, radius, { color: colors.fg, backgroundColor: colors.card, borderColor: colors.border }]} {...options} />
    </View>
  );
  const action = (label, callback, disabled, selected = false) => (
    <TouchableOpacity key={label} onPressIn={haptic} onPress={callback} disabled={disabled} accessibilityRole="button"
      accessibilityState={{ selected, disabled }} style={[styles.button, radius,
        { backgroundColor: selected ? colors.primary : colors.card, opacity: disabled ? .5 : 1 }]}>
      <Text style={{ color: selected ? colors.onPrimary : colors.fg }}>{uiText(label)}</Text>
    </TouchableOpacity>
  );
  return <>
    <View style={styles.row}>
      {modes.map(([mode, label]) => action(label, () => edit({ protocol: mode }), locked, profile.protocol === mode))}
    </View>
    {field('endpoint', 'mobile_voice_endpoint', { keyboardType: 'url', placeholder: 'ws://192.168.1.2:8080/v1/realtime' })}
    {field('model', 'mobile_voice_live_model')}
    {field('instructions', 'mobile_voice_live_instructions', { multiline: true })}
    {profile.protocol === 'haru' && field('reference', 'mobile_voice_live_reference', { placeholder: 'voices/haru.wav' })}
    {field('api_key', 'mobile_voice_key', { secureTextEntry: true, autoComplete: 'off',
      placeholder: savedKey ? uiText('mobile_voice_key_saved') : '' })}
    {savedKey && !profile.api_key && <View style={styles.row}>
      <Text style={{ color: colors.fg }}>{uiText('mobile_voice_clear_key')}</Text>
      <Switch accessibilityLabel={uiText('mobile_voice_clear_key')} value={profile.clearKey} disabled={locked}
        onValueChange={clearKey => { haptic(); edit({ clearKey }); }} />
    </View>}
    <Text style={{ color: colors.muted }}>{uiText('mobile_voice_live_help')}</Text>
    <View style={styles.row}>
      {action('mobile_ide_save', live.save, locked || !profile.endpoint.trim())}
      {phase === 'connecting' || phase === 'active'
        ? action('mobile_voice_live_end', () => live.stop(), false, true)
        : action('mobile_voice_live_start', live.start, locked || !ready, true)}
    </View>
    {phase === 'connecting' && <Text style={{ color: colors.muted }}>{uiText('mobile_voice_live_connecting')}</Text>}
    {phase === 'active' && <Text accessibilityLiveRegion="polite" style={{ color: colors.primary }}>{uiText('mobile_voice_live_active')}</Text>}
    {!!error && <Text accessibilityRole="alert" style={{ color: colors.error }}>{uiText('mobile_' + error)}</Text>}
    {!!transcript && <Text selectable style={{ color: colors.fg }}>{transcript}</Text>}
  </>;
}

const styles = StyleSheet.create({
  row: { flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', gap: 8 },
  field: { gap: 5 },
  input: { minHeight: 44, borderWidth: 1, paddingHorizontal: 10 },
  button: { minHeight: 42, justifyContent: 'center', paddingHorizontal: 12 },
});
