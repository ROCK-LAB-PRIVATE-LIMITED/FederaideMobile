const runtimes = {
  'arm64-v8a': { abi: 'arm64-v8a', bootstrap: 'bootstrap-aarch64.zip' },
  x86_64: { abi: 'x86_64', bootstrap: 'bootstrap-x86_64.zip' },
};

function androidRuntime() {
  const abi = process.env.FEDERAIDE_ANDROID_ABI || 'arm64-v8a';
  if (!Object.hasOwn(runtimes, abi)) throw new Error(`Unsupported FEDERAIDE_ANDROID_ABI: ${abi}`);
  return runtimes[abi];
}

module.exports = { androidRuntime };
