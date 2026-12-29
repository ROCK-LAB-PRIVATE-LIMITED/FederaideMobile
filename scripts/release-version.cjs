const fs = require('node:fs');
const path = require('node:path');
const root = path.resolve(__dirname, '..');
const pins = JSON.parse(fs.readFileSync(path.join(root, 'VERSION'), 'utf8'));
const keys = ["app", "core"];
for (const key of keys) {
  if (typeof pins[key] !== 'string' || !/^v(?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2}$/.test(pins[key])) {
    throw new Error(`Expected vMAJOR.MINOR.PATCH for ${key} in VERSION`);
  }
}
if (Object.keys(pins).length !== keys.length) throw new Error('Unexpected fields in VERSION');
const version = pins.app.slice(1);
module.exports = version;

if (require.main === module) {
  const option = process.argv[2];
  if (!option) console.log(version);
  else if (keys.includes(option)) console.log(pins[option]);
  else throw new Error(`Unknown version field: ${option}`);
}
