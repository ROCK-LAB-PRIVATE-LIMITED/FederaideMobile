const fs = require('node:fs');
const path = require('node:path');
const { withAndroidStyles, withDangerousMod } = require('@expo/config-plugins');

module.exports = function withLaunchBrand(config) {
  config = withAndroidStyles(config, mod => {
    const splash = mod.modResults.resources.style.find(style => style.$.name === 'Theme.App.SplashScreen');
    const values = {
      'android:windowBackground': '@drawable/mobile_launch',
      'android:windowSplashScreenBackground': '#060709',
      'android:windowSplashScreenAnimatedIcon': '@drawable/mobile_launch_brand',
    };
    splash.item = (splash.item || []).filter(item => !(item.$.name in values));
    for (const [name, value] of Object.entries(values)) splash.item.push({ $: { name }, _: value });
    return mod;
  });
  return withDangerousMod(config, ['android', async mod => {
    const res = path.join(mod.modRequest.platformProjectRoot, 'app/src/main/res');
    fs.mkdirSync(path.join(res, 'drawable-xxxhdpi'), {recursive: true});
    fs.mkdirSync(path.join(res, 'drawable'), {recursive: true});
    fs.copyFileSync(path.join(mod.modRequest.projectRoot, 'assets/launch-brand.png'),
      path.join(res, 'drawable-xxxhdpi/mobile_launch_brand.png'));
    fs.writeFileSync(path.join(res, 'drawable/mobile_launch.xml'),
      '<layer-list xmlns:android="http://schemas.android.com/apk/res/android"><item><shape><solid android:color="#060709"/></shape></item><item><bitmap android:gravity="center" android:src="@drawable/mobile_launch_brand"/></item></layer-list>');
    return mod;
  }]);
};
