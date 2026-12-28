const fs = require('node:fs');
const path = require('node:path');
const root = path.resolve(__dirname, '..');
const tag = fs.readFileSync(path.join(root, 'VERSION'), 'utf8').trim();
if (!/^v(?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2}$/.test(tag)) {
  throw new Error('Expected vMAJOR.MINOR.PATCH in VERSION');
}
const version = tag.slice(1);
module.exports = version;
if (require.main === module) console.log(version);
