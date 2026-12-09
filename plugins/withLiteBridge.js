const { withDangerousMod } = require('expo/config-plugins');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const { androidRuntime } = require('./androidRuntime');

module.exports = function withLiteBridge(config) {
  return withDangerousMod(config, ['android', async config => {
    const { projectRoot, platformProjectRoot } = config.modRequest;
    const libs = path.join(platformProjectRoot, 'app', 'src', 'main', 'jniLibs', androidRuntime().abi);
    fs.mkdirSync(libs, { recursive: true });

    // Android extracts executable native libraries from the signed APK to an executable location.
    execFileSync('bash', [
      path.join(projectRoot, 'scripts', 'build-lite-bridge.sh'),
      path.join(libs, 'libfedlite_mobile.so'),
    ], { cwd: projectRoot, stdio: 'inherit' });
    execFileSync('bash', [
      path.join(projectRoot, 'scripts', 'build-whisper.sh'),
      path.join(libs, 'libfedlite_whisper.so'),
      path.join(platformProjectRoot, 'app', 'src', 'main', 'assets', 'licenses', 'whisper.cpp.txt'),
    ], { cwd: projectRoot, stdio: 'inherit' });
    execFileSync('bash', [
      path.join(projectRoot, 'scripts', 'bundle-chat-renderer.sh'),
      path.join(projectRoot, 'rendererBundle.generated.js'),
    ], { cwd: projectRoot, stdio: 'inherit' });
    return config;
  }]);
};
