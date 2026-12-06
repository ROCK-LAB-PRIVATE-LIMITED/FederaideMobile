const { parseCatalog } = require('./parseCatalog');

module.exports.transform = function transform(args) {
  const expoRoot = require('node:path').dirname(require.resolve('expo/package.json'));
  const upstream = require(require.resolve('@expo/metro-config/babel-transformer', { paths: [expoRoot] }));
  if (!args.filename.endsWith('ui_text_mobile.csv')) return upstream.transform(args);
  const catalog = parseCatalog(args.src);
  return upstream.transform({
    ...args,
    filename: `${args.filename}.js`,
    src: `module.exports = ${JSON.stringify(catalog)};`,
  });
};
