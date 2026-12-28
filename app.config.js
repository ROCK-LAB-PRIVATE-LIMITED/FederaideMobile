const fs = require('node:fs');
const path = require('node:path');
const { parseCatalog } = require('./scripts/parseCatalog');
const version = require('./scripts/release-version.cjs');

module.exports = ({ config }) => {
  const catalog = parseCatalog(fs.readFileSync(path.join(__dirname, 'assets/ui_text_mobile.csv'), 'utf8'));
  const name = catalog.en.mobile_lite_app_name;
  return {
    ...config,
    name,
    version,
    locales: Object.fromEntries(Object.entries(catalog).map(([language, messages]) => [
      language, { android: { app_name: messages.mobile_lite_app_name || name } },
    ])),
  };
};
