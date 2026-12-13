// A second deadline bounds the React state even if Android never returns a callback.
export async function authenticateDevice(native, title, credentialLabel, pinOnly = false) {
  let timer;
  try {
    return await Promise.race([
      native.authenticateDevice(title, credentialLabel, pinOnly),
      new Promise(resolve => {
        timer = setTimeout(() => {
          native.cancelDeviceAuthentication().catch(() => {});
          resolve('timed_out');
        }, 55000);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}

export async function authorizeDeviceKeyring(native, title, credentialLabel, operation, pinOnly = false) {
  if (!await native.hasDeviceScreenLock()) return { status: 'screen_lock_required' };
  const result = await authenticateDevice(native, title, credentialLabel, pinOnly);
  if (result !== 'success') return { status: result };
  try {
    return { status: 'ok', value: await operation() };
  } catch (error) {
    if (pinOnly || error?.code !== 'DEVICE_KEYRING_REAUTH') throw error;
    const fallback = await authenticateDevice(native, title, credentialLabel, true);
    if (fallback !== 'success') return { status: fallback };
    return { status: 'ok', value: await operation() };
  }
}

export function canRetryWithScreenLock(status) {
  return status === 'interrupted' || status === 'timed_out' || status === 'unavailable';
}

export function deviceAuthErrorKey(status) {
  switch (status) {
    case 'cancelled': return 'mobile_device_auth_cancelled';
    case 'timed_out': return 'mobile_device_auth_timed_out';
    case 'unavailable': return 'mobile_device_screen_lock_required';
    default: return 'mobile_device_auth_interrupted';
  }
}
