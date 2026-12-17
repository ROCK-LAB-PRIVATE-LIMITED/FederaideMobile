const { withDangerousMod } = require('expo/config-plugins');
const { execFileSync } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const { androidRuntime } = require('./androidRuntime');

function exposeNavigationFrame(projectRoot) {
  const client = path.join(projectRoot, 'node_modules', 'react-native-webview', 'android', 'src',
    'main', 'java', 'com', 'reactnativecommunity', 'webview', 'RNCWebViewClient.java');
  let source = fs.readFileSync(client, 'utf8');
  const mainFrameSignature = 'private boolean shouldOverrideUrlLoading(WebView view, String url, boolean isTopFrame)';
  if (source.includes(mainFrameSignature)) return;
  const patches = [
    ['public boolean shouldOverrideUrlLoading(WebView view, String url) {',
      'public boolean shouldOverrideUrlLoading(WebView view, String url) {\n' +
      '        return shouldOverrideUrlLoading(view, url, true);\n    }\n\n    ' + mainFrameSignature + ' {'],
    ['event.putDouble("lockIdentifier", lockIdentifier);',
      'event.putBoolean("isTopFrame", isTopFrame);\n            event.putDouble("lockIdentifier", lockIdentifier);'],
    ['            UIManagerHelper.getEventDispatcherForReactTag((ReactContext) view.getContext(), reactTag).dispatchEvent(new TopShouldStartLoadWithRequestEvent(\n' +
      '                    reactTag,\n                    createWebViewEvent(view, url)));',
      '            final WritableMap event = createWebViewEvent(view, url);\n' +
      '            event.putBoolean("isTopFrame", isTopFrame);\n' +
      '            UIManagerHelper.getEventDispatcherForReactTag((ReactContext) view.getContext(), reactTag).dispatchEvent(new TopShouldStartLoadWithRequestEvent(reactTag, event));'],
    ['return this.shouldOverrideUrlLoading(view, url);', 'return shouldOverrideUrlLoading(view, url, request.isForMainFrame());'],
  ];
  for (const [before, after] of patches) {
    if (!source.includes(before)) throw new Error('Could not add frame information to Android WebView navigation events.');
    source = source.replace(before, after);
  }
  fs.writeFileSync(client, source);
}

module.exports = function withLiteBridge(config) {
  return withDangerousMod(config, ['android', async config => {
    const { projectRoot, platformProjectRoot } = config.modRequest;
    exposeNavigationFrame(projectRoot);
    const libs = path.join(platformProjectRoot, 'app', 'src', 'main', 'jniLibs', androidRuntime().abi);
    fs.mkdirSync(libs, { recursive: true });

    // Android extracts executable native libraries from the signed APK to an executable location.
    execFileSync('bash', [
      path.join(projectRoot, 'scripts', 'build-lite-bridge.sh'),
      path.join(libs, 'libfedlite_mobile.so'),
    ], { cwd: projectRoot, stdio: 'inherit' });
    execFileSync('bash', [
      path.join(projectRoot, 'scripts', 'bundle-chat-renderer.sh'),
      path.join(projectRoot, 'rendererBundle.generated.js'),
    ], { cwd: projectRoot, stdio: 'inherit' });
    return config;
  }]);
};
