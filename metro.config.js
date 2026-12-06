const { getDefaultConfig } = require('expo/metro-config');

const config = getDefaultConfig(__dirname);
config.resolver.sourceExts.push('csv');
config.transformer.babelTransformerPath = require.resolve('./scripts/catalogTransformer');

module.exports = config;
