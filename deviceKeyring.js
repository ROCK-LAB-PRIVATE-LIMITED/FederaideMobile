// Android authentication authorizes the Keystore operation. The FedLite
// password stays on the native side of the WebView boundary.
export async function authorizeDeviceKeyring(native, authentication, title, operation) {
  if (!await native.hasDeviceScreenLock()) return { status: 'screen_lock_required' };
  const result = await authentication.authenticateAsync({
    promptMessage: title,
    biometricsSecurityLevel: 'strong',
    disableDeviceFallback: false,
  });
  if (!result.success) {
    if (!['not_available', 'not_enrolled', 'lockout', 'passcode_not_set'].includes(result.error) ||
        !await native.confirmDeviceCredential(title)) return { status: 'cancelled' };
    return { status: 'ok', value: await operation() };
  }
  try {
    return { status: 'ok', value: await operation() };
  } catch (error) {
    if (error?.code !== 'DEVICE_KEYRING_REAUTH') throw error;
    if (!await native.confirmDeviceCredential(title)) return { status: 'cancelled' };
    return { status: 'ok', value: await operation() };
  }
}
