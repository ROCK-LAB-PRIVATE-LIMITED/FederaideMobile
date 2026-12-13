import React, { useCallback, useEffect, useRef, useState } from 'react';
import { AppState, KeyboardAvoidingView, Linking, PermissionsAndroid, ScrollView, StyleSheet, Switch, Text, TextInput, TouchableOpacity, View } from 'react-native';
import { uiText } from './uiText';

const baseProfile = { provider: '', endpoint: '', account: '', model: '', voice: '', ca_path: '', language: '', auto: false, affect: false, sentences: false };
const elevenLabsSpeechDefault = 'https://api.elevenlabs.io';
const voiceSample = () => uiText('mobile_voice_preview_sample');
const voiceSettings = form => {
  const { has_key: _masked, ...profile } = form.profile;
  return { ...profile, api_key: form.key };
};
function newForm(config, kind, agent) {
  const speech = config.speech?.[agent];
  const dictation = config.dictation?.[agent];
  const speechRoutes = config.speech_routes?.[agent] || {};
  const connection = config.fedvoice_connection?.endpoint ? config.fedvoice_connection :
    speech?.provider === 'fedvoice' ? speech : dictation?.provider === 'fedvoice' ? dictation : null;
  const shared = { kind, agent, team: config.team, agents: config.agents || [],
    sharedKey: config.elevenlabs_shared_key, key: '', clearKey: false,
    hasElevenLabsReference: config.reference_agents?.includes(agent) };
  if (kind === 'fedvoice') {
    const stored = speechRoutes.fedvoice || (speech?.provider === 'fedvoice' ? speech : null);
    const profile = { ...baseProfile, ...(stored || connection), provider: 'fedvoice',
      endpoint: stored?.endpoint || connection?.endpoint || config.fedvoice_default || '',
      voice: stored?.voice || '', language: stored?.language || '', auto: !!stored?.auto, affect: !!stored?.affect,
      has_key: stored?.has_key ?? !!connection?.has_key,
      speech_enabled: speech?.provider === 'fedvoice' && !speech.disabled };
    return { ...shared, profile,
      originalEndpoint: profile.endpoint, originalAccount: profile.account, key: '', design: { sample: voiceSample(), instructions: '' } };
  }
  if (kind === 'dictation') {
    const profile = { ...baseProfile, ...dictation };
    return { ...shared, profile, originalEndpoint: profile.endpoint, originalAccount: profile.account,
      dictationRoutes: config.dictation_routes?.[agent] || {},
      fedVoiceConnection: { ...baseProfile, ...connection, endpoint: connection?.endpoint || config.fedvoice_default || '' } };
  }
  const stored = speechRoutes.elevenlabs || (speech?.provider === 'elevenlabs' ? speech : null);
  const profile = { ...baseProfile, provider: 'elevenlabs', endpoint: elevenLabsSpeechDefault,
    has_key: !!shared.sharedKey, ...stored, disabled: speech?.provider !== 'elevenlabs' || speech.disabled };
  return { ...shared, profile, originalEndpoint: profile.endpoint, originalAccount: profile.account };
}

export function useVoice(native, sendRequest, relay) {
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const previewRequest = useRef('');
  const pendingDrafts = useRef(new Map());
  const pendingReferences = useRef(new Map());
  const voiceDraft = useRef(null);
  const openingWav = useRef(false);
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
  const paragraphQueue = useRef([]);
  const paragraphPending = useRef(false);
  const alive = useRef(true);

  const notice = useCallback((code) => relay({ type: 'voice_notice', text: uiText('mobile_' + code) }), [relay]);
  const publish = useCallback((recordingNow = !!recording.current && !recording.current.starting) => {
    const error = dictationError.current;
    relay({ type: 'voice_state', recording: recordingNow, busy: !!dictating.current,
      dictation: enabled.current && !!config.current?.dictation?.[context.current.agent]?.provider,
      text: error ? uiText('mobile_' + error) : recordingNow ? uiText('mobile_voice_recording_now') :
        dictating.current ? uiText('mobile_voice_transcribing') : '', error: !!error,
      speech: enabled.current ? Object.entries(config.current?.speech || {}).filter(([, p]) => p.provider && !p.disabled).map(([name]) => name) : [] });
  }, [relay]);
  const discardDraft = useCallback(() => {
    const draft = voiceDraft.current;
    voiceDraft.current = null;
    if (draft) sendRequest({ ...draft, action: 'voice_draft_discard' }, undefined, nextID()).catch(() => {});
  }, [sendRequest]);
  const discardPreview = useCallback(() => {
    if (previewRequest.current) {
      previewRequest.current = '';
      setBusy(false);
    }
    discardDraft();
    setForm(previous => previous && { ...previous, draftReady: false, activity: '' });
  }, [discardDraft]);
  const close = useCallback(() => {
    openRequest.current = '';
    saveRequest.current = '';
    previewRequest.current = '';
    discardDraft();
    native?.stopVoiceAudio?.().catch(() => {});
    setBusy(false);
    setForm(null);
  }, [discardDraft, native]);
  const finishPlayback = useCallback(id => {
    const pending = playbackRequests.current.get(id);
    if (pending) relay({ type: 'voice_playback', id, pending: false });
    playbackRequests.current.delete(id);
    return pending;
  }, [relay]);
  const stopSpeech = useCallback(() => {
    playbackEpoch.current++;
    paragraphQueue.current = [];
    paragraphPending.current = false;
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
  const cancelDictation = useCallback(() => {
    const wasRecording = recording.current;
    recording.current = null;
    endDictation(dictating.current, true);
    dictationError.current = '';
    if (wasRecording && !wasRecording.starting) native?.discardVoiceRecording?.().catch(() => {});
    publish();
  }, [endDictation, native, publish]);
  const cancelAudio = useCallback(() => {
    cancelDictation();
    stopSpeech();
  }, [cancelDictation, stopSpeech]);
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
    const visibility = AppState.addEventListener('change', state => {
      if (state === 'background' && !openingMic.current) cancelAudio();
    });
    return () => {
      alive.current = false;
      visibility.remove();
      cancelAudio();
    };
  }, [cancelAudio]);

  const nextID = () => 'voice-' + (++requests.current);
  const open = useCallback((kind = 'fedvoice') => {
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
    if (!enabled.current || !profile?.provider || profile.disabled || (auto && (!profile.auto || profile.sentences)) || !text || AppState.currentState !== 'active') return;
    if (recording.current || playbackRequests.current.size >= 4) return;
    text = text.slice(0, 24000);
    if (Array.from(playbackRequests.current.values()).some(item => item.agent === agent && item.text === text)) return;
    const id = nextID();
    const operation = auto ? 'auto' : profile.sentences ? 'prepare_paragraphs' : 'manual';
    playbackRequests.current.set(id, { epoch: playbackEpoch.current, agent, text, bubble });
    relay({ type: 'voice_playback', id, agent, text, bubble, pending: true });
    sendRequest({ action: 'voice_speak', name: agent, text,
      operation, session_id: context.current.session }, undefined, id).catch(() => {
      if (finishPlayback(id)) notice('voice_failed');
    });
  }, [finishPlayback, relay, sendRequest, notice]);

  const sendParagraph = useCallback(function pump() {
    if (paragraphPending.current || !enabled.current || recording.current || AppState.currentState !== 'active') return;
    if (playbackRequests.current.size >= 4) return;
    let next;
    while ((next = paragraphQueue.current.shift())) {
      const profile = config.current?.speech?.[next.agent];
      if (profile?.provider && profile.sentences && (next.manual || profile.auto) && !profile.disabled) break;
    }
    if (!next) return;
    const { agent, text, manual, bubble } = next;
    const id = nextID();
    paragraphPending.current = true;
    playbackRequests.current.set(id, { epoch: playbackEpoch.current, agent, text, paragraph: true });
    relay({ type: 'voice_playback', id, agent, text, bubble, pending: true });
    sendRequest({ action: 'voice_speak', name: agent, text, operation: manual ? 'manual_paragraph' : 'paragraph',
      session_id: context.current.session }, undefined, id).catch(() => {
      if (!finishPlayback(id)) return;
      paragraphPending.current = false;
      notice('voice_failed');
      pump();
    });
  }, [finishPlayback, relay, sendRequest, notice]);

  const queueParagraphs = useCallback((agent, paragraphs) => {
    const profile = config.current?.speech?.[agent];
    if (!enabled.current || !profile?.provider || !profile.sentences || !profile.auto || profile.disabled ||
      recording.current || AppState.currentState !== 'active') return;
    for (const text of paragraphs) {
      if (text && paragraphQueue.current.length < 224) paragraphQueue.current.push({ agent, text: text.slice(0, 24000) });
    }
    sendParagraph();
  }, [sendParagraph]);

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
      await sendRequest({ action: 'voice_transcribe', name: scope.agent, source_path: path, session_id: scope.session }, undefined, request.id);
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
    const dictation = config.current?.dictation?.[context.current.agent];
    if (!dictation?.provider) return;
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
      const agent = status.active_agent || (status.team === previous.team ? previous.agent : '');
      if (status.team !== previous.team || status.session_id !== previous.session) {
        if (previous.session && status.team === previous.team) discardPreview();
        context.current = { team: status.team, session: status.session_id, agent };
        cancelAudio();
      } else if (agent !== previous.agent) {
        context.current = { ...previous, agent };
        cancelDictation();
      }
      if (status.team !== previous.team) {
        close();
        config.current = null;
        publish();
        sendRequest({ action: 'voice_get' }, undefined, nextID()).catch(() => {});
      }
    }
    if (message.type !== 'response' || !message.action?.startsWith('voice_')) return false;
    const draftIdentity = pendingDrafts.current.get(message.id);
    if (message.draft_id && draftIdentity) {
      const draft = { ...draftIdentity, call_id: message.draft_id };
      if (previewRequest.current?.id === message.id) voiceDraft.current = draft;
      else sendRequest({ ...draft, action: 'voice_draft_discard' }, undefined, nextID()).catch(() => {});
    }
    if (message.pending) {
      return true;
    }
    pendingDrafts.current.delete(message.id);
    const reference = pendingReferences.current.get(message.id);
    if (reference) {
      pendingReferences.current.delete(message.id);
      native.deleteVoiceAudio(reference).catch(() => {});
    }
    switch (message.action) {
      case 'voice_preview':
      case 'voice_draft':
      case 'voice_draft_replay':
      case 'voice_draft_accept': {
        const request = previewRequest.current;
        const current = request?.id === message.id;
        if (current) {
          previewRequest.current = '';
          setBusy(false);
          if (message.ok && message.voice) voiceDraft.current = null;
          setForm(previous => previous && { ...previous,
            error: message.ok ? '' : message.code || 'voice_failed', activity: '',
            draftReady: message.voice ? false : message.draft_id ? true : previous.draftReady,
            ...(message.voice ? { accepted: true, design: { ...previous.design, instructions: '' },
              profile: { ...previous.profile, voice: message.voice } } : {}),
          });
        }
        if (message.audio_path) {
          const action = current && message.ok && AppState.currentState === 'active' ?
            native.playVoiceAudio(message.audio_path) : native.deleteVoiceAudio(message.audio_path);
          action.catch(() => notice('voice_failed'));
        }
        break;
      }
      case 'voice_get':
        if (message.ok && message.team === context.current.team) {
          config.current = message;
          if (!context.current.agent) context.current.agent = message.active_agent;
          publish(!!recording.current && !recording.current.starting);
        }
        if (openRequest.current === message.id) {
          openRequest.current = '';
          setBusy(false);
          if (config.current && message.ok && message.team === context.current.team) {
            const agent = context.current.agent || message.agents?.[0];
            const kind = message.operation === 'dictation' ? 'dictation' :
              message.speech?.[agent]?.provider === 'elevenlabs' ? 'speech' : 'fedvoice';
            setForm(newForm(message, kind, agent));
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
        config.current.fedvoice_connection = message.fedvoice_connection;
        config.current[message.operation === 'dictation' ? 'dictation' : 'speech'][message.agent] = message.profile;
        config.current.speech_routes[message.agent] = message.speech_routes;
        config.current.dictation_routes[message.agent] = message.dictation_routes;
        config.current.dictation = Object.fromEntries(Object.entries(config.current.dictation).map(([name, profile]) =>
          [name, profile.provider === 'elevenlabs' ? { ...profile, has_key: message.elevenlabs_shared_key } : profile]));
        publish();
        setForm(previous => previous && {
          ...newForm(config.current, previous.kind, previous.agent), design: previous.design,
          draftReady: previous.draftReady, accepted: previous.accepted, saved: true,
        });
        break;
      case 'voice_speak': {
        if (message.reference_agent && config.current?.team === message.team) {
          const name = message.reference_agent;
          config.current.reference_agents = [...new Set([...(config.current.reference_agents || []), name])];
          setForm(previous => previous?.agent === name ? { ...previous, hasElevenLabsReference: true } : previous);
        }
        const playback = finishPlayback(message.id);
        if (playback?.paragraph) paragraphPending.current = false;
        const current = playback?.epoch === playbackEpoch.current && AppState.currentState === 'active' &&
          !recording.current && (!message.session_id || (message.session_id === context.current.session && message.team === context.current.team));
        if (current && Array.isArray(message.paragraphs)) {
          for (const text of message.paragraphs) {
            paragraphQueue.current.push({ agent: playback.agent, text, manual: true, bubble: playback.bubble });
          }
        }
        for (const path of message.audio_paths || []) {
          const action = current ? native.playVoiceAudio(path) : native.deleteVoiceAudio(path);
          action.catch(() => notice('voice_failed'));
        }
        if (current && !message.ok) notice(message.code || 'voice_failed');
        if (playback) sendParagraph();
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
  }, [cancelAudio, cancelDictation, close, discardPreview, endDictation, finishPlayback, native, notice, publish, relay, reportDictationError, sendRequest, sendParagraph]);

  function select(kind, agent) {
    if (busy || !config.current || (form.kind === kind && form.agent === agent)) return;
    discardDraft();
    if (agent !== form.agent && kind !== 'dictation') {
      kind = config.current.speech?.[agent]?.provider === 'elevenlabs' ? 'speech' : 'fedvoice';
    }
    const next = newForm(config.current, kind, agent);
    setForm(next);
  }
  function save() {
    if (!form || busy) return;
    const id = nextID();
    saveRequest.current = id;
    setBusy(true);
    sendRequest({ action: 'voice_save', path: form.team, name: form.agent, operation: form.kind,
      settings: voiceSettings(form), purge: form.clearKey }, undefined, id).catch(() => {
      if (saveRequest.current !== id) return;
      saveRequest.current = '';
      setBusy(false);
      setForm(previous => previous && { ...previous, error: 'voice_failed' });
    });
  }
  function runPreview(action, operation, sourcePath) {
    if (!form || busy) return;
    if (action === 'voice_draft') discardDraft();
    const id = nextID();
    const identity = { name: form.agent, path: form.team, session_id: context.current.session };
    if (action === 'voice_draft') pendingDrafts.current.set(id, identity);
    if (sourcePath) pendingReferences.current.set(id, sourcePath);
    previewRequest.current = { id, ...identity };
    setBusy(true);
    setForm(previous => previous && { ...previous, error: '', accepted: false,
      activity: action === 'voice_draft' && operation === 'design' ? 'mobile_voice_generating' : 'mobile_voice_preview_working',
      ...(action === 'voice_draft' ? { draftReady: false } : {}) });
    stopSpeech();
    sendRequest({ action, operation, ...identity, ...(voiceDraft.current ? { call_id: voiceDraft.current.call_id } : {}),
      settings: voiceSettings(form), purge: form.clearKey,
      text: operation === 'reference' || operation === 'elevenlabs_reference' ? '' : form.design.sample,
      config: operation === 'design' ? form.design.instructions : '',
      source_path: sourcePath }, undefined, id).catch(() => {
      if (sourcePath) {
        pendingReferences.current.delete(id);
        native.deleteVoiceAudio(sourcePath).catch(() => {});
      }
      if (previewRequest.current?.id !== id) return;
      previewRequest.current = '';
      pendingDrafts.current.delete(id);
      setBusy(false);
      setForm(previous => previous && { ...previous, error: 'voice_failed', activity: '' });
    });
  }
  async function chooseWav() {
    if (!form || busy || openingWav.current) return;
    const scope = context.current;
    openingWav.current = true;
    setBusy(true);
    try {
      const path = await native.pickVoiceWav();
      if (path && alive.current && scope === context.current) {
        runPreview('voice_draft', 'reference', path);
        return;
      }
      if (path) await native.deleteVoiceAudio(path);
      setBusy(false);
    } catch (_) {
      setBusy(false);
      setForm(previous => previous && { ...previous, error: 'voice_reference_invalid' });
    } finally {
      openingWav.current = false;
    }
  }
  function clearVoiceDraft() {
    if (form?.activity === 'mobile_voice_generating') {
      previewRequest.current = '';
      setBusy(false);
    }
    discardDraft();
    setForm(previous => previous && { ...previous, draftReady: false, activity: '' });
  }
  return { form, setForm, busy, select, save, close, stopSpeech, speak, queueParagraphs, dictate, receive, open, reset, publish,
    runPreview, chooseWav, clearVoiceDraft, setEnabled };
}

export function VoicePanel({ voice, colors, radius, haptic }) {
  const { form, setForm, busy, select, save, close } = voice;
  const [agentsExpanded, setAgentsExpanded] = useState(false);
  const scroll = useRef(null);
  const error = form?.error;
  useEffect(() => {
    if (['voice_credentials', 'voice_account_mismatch', 'voice_cert_invalid', 'voice_hostname_unresolved',
      'voice_server_unreachable', 'voice_lan_rejected'].includes(error)) {
      scroll.current?.scrollTo({ y: 0, animated: false });
    }
  }, [error]);
  if (!form) return null;
  const { profile, kind } = form;
  const fedVoice = kind === 'fedvoice';
  const speech = kind === 'speech';
  const dictation = kind === 'dictation';
  const fedVoiceFields = fedVoice || dictation && profile.provider === 'fedvoice';
  const hasSavedKey = fedVoiceFields || speech ? !!profile.has_key && profile.endpoint.trim().replace(/\/+$/, '') === form.originalEndpoint && (!fedVoiceFields ||
      profile.account.trim().toLowerCase() === (form.originalAccount || '').toLowerCase()) :
    !!form.sharedKey;
  const canPreview = !!form.agent && (hasSavedKey || !!form.key.trim());
  const patch = (name, value) => {
    if (name === 'endpoint' || name === 'account') voice.clearVoiceDraft();
    setForm(previous => ({ ...previous, error: '', saved: false,
      profile: { ...previous.profile, [name]: value,
        ...(name === 'endpoint' && value.trim() !== previous.originalEndpoint ? { ca_path: '', voice: '' } : {}) } }));
  };
  const button = (label, onPress, active = false, disabled = busy) => (
    <TouchableOpacity key={label} accessibilityRole="button" accessibilityState={{ selected: active, disabled }}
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
  const toggle = (label, value, onValueChange, disabled = busy) => (
    <View style={styles.switchRow}>
      <Text style={{ color: disabled ? colors.muted : colors.fg, flex: 1 }}>{uiText(label)}</Text>
      <Switch accessibilityLabel={uiText(label)} value={!!value} disabled={disabled}
        trackColor={{ false: colors.border, true: colors.primary }} thumbColor={value ? colors.onPrimary : colors.fg}
        onValueChange={value => { haptic(); onValueChange(value); }} />
    </View>
  );
  const keyField = label => field(label, form.key, key => {
    if (fedVoice) voice.clearVoiceDraft();
    setForm(previous => ({ ...previous, key, clearKey: false, error: '', saved: false }));
  }, { secureTextEntry: true, autoComplete: 'off', placeholder: hasSavedKey ? uiText('mobile_voice_key_saved') : '' });
  const chooseDictation = provider => setForm(previous => {
    if (provider === previous.profile.provider) return previous;
    const nextProfile = { ...baseProfile, ...(provider === 'fedvoice' ? previous.fedVoiceConnection : {}), ...previous.dictationRoutes[provider], provider };
    return { ...previous, profile: nextProfile, originalEndpoint: nextProfile.endpoint, originalAccount: nextProfile.account,
      key: '', clearKey: false, error: '', saved: false };
  });
  const preview = () => {
    if (form.draftReady) voice.runPreview('voice_draft_replay');
    else if (form.design.instructions.trim()) voice.runPreview('voice_draft', 'design');
    else voice.runPreview('voice_preview');
  };
  return (
    <KeyboardAvoidingView style={[styles.card, radius, { backgroundColor: colors.surface, borderColor: colors.border }]}>
      <Text accessibilityRole="header" style={[styles.title, { color: colors.fg }]}>{uiText('mobile_voice_title')}</Text>
      <TouchableOpacity accessibilityRole="button" accessibilityState={{ expanded: agentsExpanded, disabled: busy }}
        accessibilityLabel={uiText('mobile_voice_agent_selection', { agent: form.agent || '' })}
        disabled={busy || form.agents.length < 2} onPressIn={haptic} onPress={() => setAgentsExpanded(open => !open)}
        style={[styles.button, styles.agentPicker, radius, { backgroundColor: colors.card }]}>
        <Text style={{ color: colors.fg }}>{uiText('mobile_voice_agent_selection', { agent: form.agent || '' })}</Text>
        {form.agents.length > 1 && <Text style={{ color: colors.fg }}>{agentsExpanded ? '▴' : '▾'}</Text>}
      </TouchableOpacity>
      {agentsExpanded && <ScrollView style={styles.agentList} keyboardShouldPersistTaps="handled">
        {form.agents.map(agent => button(agent, () => {
          setAgentsExpanded(false);
          select(kind, agent);
        }, agent === form.agent))}
      </ScrollView>}
      <View style={styles.row}>
        {button(uiText('mobile_voice_fedvoice_speech'), () => select('fedvoice', form.agent), fedVoice)}
        {button(uiText('mobile_voice_elevenlabs_speech'), () => select('speech', form.agent), speech)}
        {button(uiText('mobile_voice_dictation'), () => select('dictation', form.agent), dictation)}
      </View>
      <ScrollView ref={scroll} keyboardShouldPersistTaps="handled" contentContainerStyle={styles.body}>
        {dictation && <View style={styles.row}>
          {button(uiText('mobile_voice_off'), () => chooseDictation(''), !profile.provider)}
          {button(uiText('mobile_voice_elevenlabs'), () => chooseDictation('elevenlabs'), profile.provider === 'elevenlabs')}
          {button(uiText('mobile_voice_fedvoice'), () => chooseDictation('fedvoice'), profile.provider === 'fedvoice')}
        </View>}
        {fedVoiceFields && <>
          {field('mobile_voice_endpoint', profile.endpoint, value => patch('endpoint', value), { keyboardType: 'url' })}
          {field('mobile_voice_fedvoice_account', profile.account, value => patch('account', value))}
          {keyField('mobile_voice_key')}
          {fedVoice && /^https:\/\//i.test(profile.endpoint) &&
            field('mobile_voice_cert_path', profile.ca_path, value => patch('ca_path', value))}
        </>}
        {fedVoice ? <>
          {field('mobile_voice_design_instructions', form.design.instructions, instructions => {
            voice.clearVoiceDraft();
            setForm(previous => ({ ...previous, accepted: false, error: '', design: { ...previous.design, instructions } }));
          }, { multiline: true, maxLength: 1000, placeholder: uiText('mobile_voice_description_example') })}
          <View style={styles.row}>
            {button(uiText('mobile_voice_preview'), preview, false, busy || !canPreview)}
            {button(uiText('mobile_voice_choose_wav'), voice.chooseWav, false, busy || !canPreview)}
            {form.hasElevenLabsReference && button(uiText('mobile_voice_use_elevenlabs_reference'),
              () => voice.runPreview('voice_draft', 'elevenlabs_reference'), false, busy || !canPreview)}
            {form.draftReady && button(uiText('mobile_voice_accept_preview'), () => voice.runPreview('voice_draft_accept'), true)}
            {form.activity === 'mobile_voice_generating' && button(uiText('mobile_cancel'), voice.clearVoiceDraft, false, false)}
          </View>
          {!!form.accepted && <Text accessibilityLiveRegion="polite" style={{ color: colors.fg }}>{uiText('mobile_voice_accepted')}</Text>}
          {toggle('mobile_voice_use_for_agent', profile.speech_enabled, value => patch('speech_enabled', value), busy || !form.agent)}
          {toggle('mobile_voice_auto', profile.auto, value => patch('auto', value), busy || !profile.speech_enabled)}
          {toggle('mobile_voice_guidance', profile.affect, value => patch('affect', value), busy || !profile.speech_enabled)}
        </> : <>
          {speech && toggle('mobile_voice_use_elevenlabs_for_agent', !profile.disabled, value => patch('disabled', !value))}
          {profile.provider === 'elevenlabs' && <>
            {speech && field('mobile_voice_endpoint', profile.endpoint, value => patch('endpoint', value), { keyboardType: 'url' })}
            {keyField(speech ? 'mobile_voice_key' : 'mobile_voice_team_key')}
            {hasSavedKey && !form.key && toggle(speech ? 'mobile_voice_clear_key' : 'mobile_voice_clear_team_key', form.clearKey,
              clearKey => setForm(previous => ({ ...previous, clearKey, saved: false })))}
            {field('mobile_voice_model', profile.model, value => patch('model', value), {
              placeholder: speech ? 'eleven_v4_turbo' : 'scribe_v2',
            })}
            {speech && <>
              {field('mobile_voice_eleven_id', profile.voice, value => patch('voice', value),
                { placeholder: uiText('mobile_voice_automatic') })}
              {toggle('mobile_voice_auto', profile.auto, value => patch('auto', value))}
              {toggle('mobile_voice_affect', profile.affect, value => patch('affect', value))}
              {button(uiText('mobile_voice_design'), () => Linking.openURL('https://elevenlabs.io/app/voice-lab').catch(() => {}))}
            </>}
          </>}
        </>}
        {!dictation && toggle('mobile_voice_by_paragraph', profile.sentences, value => patch('sentences', value))}
      </ScrollView>
      {!!form.activity && <Text accessibilityLiveRegion="polite" style={{ color: colors.fg }}>{uiText(form.activity)}</Text>}
      {!!form.error && <Text accessibilityRole="alert" style={{ color: colors.error }}>{uiText('mobile_' + form.error)}</Text>}
      {!!form.saved && <Text accessibilityLiveRegion="polite" style={{ color: colors.fg }}>{uiText('mobile_voice_saved')}</Text>}
      <View style={styles.row}>
        {button(uiText('mobile_ide_save'), save, true,
          busy || !form.agent)}
        {button(uiText('mobile_close'), close, false, false)}
      </View>
    </KeyboardAvoidingView>
  );
}

const styles = StyleSheet.create({
  card: { width: '92%', maxHeight: '85%', padding: 16, gap: 12, borderWidth: 1 },
  title: { fontSize: 22, fontWeight: '600' },
  body: { gap: 12, paddingVertical: 4 },
  field: { gap: 5 },
  agentPicker: { flexDirection: 'row', justifyContent: 'space-between', alignItems: 'center' },
  agentList: { maxHeight: 144, flexGrow: 0 },
  row: { flexDirection: 'row', flexWrap: 'wrap', gap: 8 },
  button: { paddingHorizontal: 12, minHeight: 42, justifyContent: 'center' },
  input: { paddingHorizontal: 10, minHeight: 44, borderWidth: 1 },
  switchRow: { flexDirection: 'row', alignItems: 'center', gap: 8 },
});
