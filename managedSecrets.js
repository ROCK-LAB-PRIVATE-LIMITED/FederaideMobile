import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Alert, AppState, KeyboardAvoidingView, ScrollView, StyleSheet, Text, TextInput, TouchableOpacity, View } from 'react-native';
import { bridgeError, isManagedSecretsAction } from './liteBridge';
import { uiText } from './uiText';

export function useManagedSecrets(send, nextID) {
  const [panel, setPanel] = useState(null);
  const pending = useRef(null);
  const opened = useRef(false);
  const team = useRef('');
  const activeTeam = useRef('');
  const cancelPending = useCallback(() => {
    clearTimeout(pending.current?.timer);
    pending.current = null;
  }, []);
  const close = useCallback(() => {
    cancelPending();
    opened.current = false;
    team.current = '';
    setPanel(null);
  }, [cancelPending]);

  useEffect(() => {
    const listener = AppState.addEventListener('change', state => {
      if (state === 'background' && opened.current) close();
    });
    return () => {
      listener.remove();
      cancelPending();
    };
  }, [cancelPending, close]);

  const request = useCallback((action, fields = {}) => {
    if (!opened.current || pending.current) return;
    const id = nextID();
    const fail = () => {
      if (pending.current?.id !== id) return;
      cancelPending();
      setPanel(current => current && { ...current, busy: false, status: uiText('mobile_secrets_failed'), error: true });
    };
    pending.current = { id, timer: setTimeout(fail, 20000) };
    setPanel(current => current && { ...current, busy: true, status: '' });
    send({ action, ...fields }, undefined, id).catch(fail);
  }, [cancelPending, nextID, send]);

  const open = useCallback(() => {
    if (opened.current) return;
    opened.current = true;
    setPanel({ team: '', names: [], busy: true, status: '', error: false, revision: 0 });
    request('managed_secrets_list');
  }, [request]);

  const receive = useCallback(message => {
    if (message.status?.team) {
      activeTeam.current = message.status.team;
      if (team.current && activeTeam.current !== team.current) close();
    }
    if (message.type !== 'response' || !isManagedSecretsAction(message.action)) return false;
    if (pending.current?.id !== message.id) return true;
    cancelPending();
    if (['authentication_required', 'authentication_failed'].includes(message.code)) {
      close();
      return false;
    }
    if (message.ok && activeTeam.current && activeTeam.current !== message.team) {
      close();
      return true;
    }
    if (!message.ok) {
      setPanel(current => current && { ...current, busy: false, status: bridgeError(message.code), error: true });
      return true;
    }
    team.current = message.team;
    setPanel(current => current && {
      team: message.team, names: message.names || [], busy: false, error: false,
      revision: current.revision + 1,
      status: message.action === 'managed_secrets_list' ? '' : uiText('mobile_secrets_updated'),
    });
    return true;
  }, [cancelPending, close]);

  const mutate = useCallback((scope, action, fields) => {
    if (scope && scope === team.current) request(action, { path: scope, ...fields });
  }, [request]);

  return { panel, open, close, receive, mutate, retry: () => request('managed_secrets_list') };
}

export function ManagedSecretsPanel({ state, colors, radius, haptic }) {
  const { panel, close, mutate, retry } = state;
  const [name, setName] = useState('');
  const [secret, setSecret] = useState('');
  const [selected, setSelected] = useState('');
  useEffect(() => {
    setName('');
    setSecret('');
    setSelected('');
  }, [panel.team, panel.revision]);

  const fieldStyle = [styles.input, radius, { color: colors.fg, backgroundColor: colors.card, borderColor: colors.border }];
  const button = (label, onPress, { disabled = false, primary = false } = {}) => (
    <TouchableOpacity accessibilityRole="button" disabled={disabled} onPressIn={haptic} onPress={onPress}
      style={[styles.button, radius, { backgroundColor: primary ? colors.primary : colors.card, opacity: disabled ? .55 : 1 }]}>
      <Text style={{ color: primary ? colors.onPrimary : colors.fg }}>{uiText(label)}</Text>
    </TouchableOpacity>
  );
  const confirmRemove = (action, mnemonic) => {
    const scope = panel.team;
    const purge = action === 'managed_secrets_purge';
    Alert.alert(uiText('mobile_secrets_title'),
      uiText(purge ? 'mobile_secrets_purge_confirm' : 'mobile_secrets_delete_confirm', { name: mnemonic }), [
        { text: uiText('mobile_cancel'), style: 'cancel' },
        { text: uiText(purge ? 'mobile_secrets_purge' : 'mobile_delete'), style: 'destructive',
          onPress: () => { setSecret(''); mutate(scope, action, { name: mnemonic, approved: true }); } },
      ], { cancelable: true });
  };

  return (
    <KeyboardAvoidingView style={[styles.card, radius, { backgroundColor: colors.surface, borderColor: colors.border }]}>
      <Text accessibilityRole="header" style={[styles.title, { color: colors.fg }]}>{uiText('mobile_secrets_title')}</Text>
      <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={styles.fields}>
        <Text style={{ color: colors.muted }}>{uiText('mobile_secrets_hint')}</Text>
        {panel.team && panel.names.length === 0 && <Text style={{ color: colors.muted }}>{uiText('mobile_secrets_empty')}</Text>}
        {panel.names.map(mnemonic => (
          <TouchableOpacity key={mnemonic} accessibilityRole="button" accessibilityState={{ selected: selected === mnemonic }}
            disabled={panel.busy} onPressIn={haptic} onPress={() => { setSelected(mnemonic); setName(mnemonic); setSecret(''); }}
            style={[styles.button, styles.row, radius, { backgroundColor: selected === mnemonic ? colors.primary : colors.card }]}>
            <Text style={{ color: selected === mnemonic ? colors.onPrimary : colors.fg }}>{'%' + mnemonic + '%'}</Text>
            <Text style={{ color: selected === mnemonic ? colors.onPrimary : colors.muted }}>••••••••</Text>
          </TouchableOpacity>
        ))}
        <Text style={{ color: colors.fg }}>{uiText('mobile_secrets_mnemonic')}</Text>
        <TextInput accessibilityLabel={uiText('mobile_secrets_mnemonic')} editable={!panel.busy && !!panel.team} maxLength={64}
          style={fieldStyle} autoCapitalize="none" autoCorrect={false} autoComplete="off" importantForAutofill="no"
          value={name} onChangeText={value => { setName(value); setSelected(panel.names.includes(value) ? value : ''); }} />
        <Text style={{ color: colors.fg }}>{uiText('mobile_secrets_value')}</Text>
        <TextInput accessibilityLabel={uiText('mobile_secrets_value')} editable={!panel.busy && !!panel.team} maxLength={65536}
          style={fieldStyle} secureTextEntry autoCapitalize="none" autoCorrect={false} autoComplete="off" importantForAutofill="no"
          value={secret} onChangeText={setSecret} placeholder={selected ? '••••••••' : undefined} placeholderTextColor={colors.muted} />
        {!!panel.status && <Text accessibilityLiveRegion="polite" style={{ color: panel.error ? colors.error : colors.fg }}>{panel.status}</Text>}
      </ScrollView>
      <View style={styles.actions}>
        {button('mobile_ide_save', () => {
          mutate(panel.team, 'managed_secrets_save', { name: name.trim(), secret });
          setSecret('');
        }, { disabled: panel.busy || !panel.team || !name.trim() || !secret, primary: true })}
        {!!selected && button('mobile_delete', () => confirmRemove('managed_secrets_delete', selected), { disabled: panel.busy })}
        {!!panel.names.length && button('mobile_secrets_purge', () => confirmRemove('managed_secrets_purge'), { disabled: panel.busy })}
        {!panel.team && panel.error && button('mobile_secrets_retry', retry, { disabled: panel.busy })}
        {button('mobile_close', close)}
      </View>
    </KeyboardAvoidingView>
  );
}

const styles = StyleSheet.create({
  card: { width: '92%', maxWidth: 580, maxHeight: '86%', padding: 16, gap: 12, borderWidth: 1 },
  title: { fontSize: 22, fontWeight: '600' },
  fields: { gap: 8 },
  row: { flexDirection: 'row', justifyContent: 'space-between' },
  input: { minHeight: 44, paddingHorizontal: 10, borderWidth: 1 },
  actions: { flexDirection: 'row', flexWrap: 'wrap', gap: 8 },
  button: { minHeight: 44, paddingHorizontal: 12, alignItems: 'center', justifyContent: 'center' },
});
