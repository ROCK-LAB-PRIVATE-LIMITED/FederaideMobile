#!/usr/bin/env bash
set -euo pipefail

output="$1"
temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT
urls=(
    'https://cdn.jsdelivr.net/npm/dompurify@3.5.1/dist/purify.min.js'
    'https://cdn.jsdelivr.net/npm/katex@0.18.10/dist/katex.min.js'
    'https://cdn.jsdelivr.net/npm/katex@0.18.10/dist/contrib/auto-render.min.js'
    'https://cdn.jsdelivr.net/npm/marked@12.0.2/marked.min.js'
    'https://cdn.jsdelivr.net/npm/marked-katex-extension@5.1.11/lib/index.umd.js'
    'https://cdn.jsdelivr.net/npm/@xterm/xterm@5.5.0/lib/xterm.js'
    'https://cdn.jsdelivr.net/npm/@xterm/addon-fit@0.10.0/lib/addon-fit.js'
)
for index in "${!urls[@]}"; do
    curl --fail --silent --show-error --location --retry 3 \
        --output "$temporary/$index.js" "${urls[$index]}"
done
curl --fail --silent --show-error --location --retry 3 \
    --output "$temporary/xterm.css" 'https://cdn.jsdelivr.net/npm/@xterm/xterm@5.5.0/css/xterm.css'
node - "$temporary" "$output" <<'JS'
const fs = require('node:fs');
const path = require('node:path');
const [, , directory, output] = process.argv;
const sources = fs.readdirSync(directory).filter(file => file.endsWith('.js')).sort().map(file =>
  fs.readFileSync(path.join(directory, file), 'utf8').replace(/<\/script/gi, '<\\/script'),
);
// Bundle Highlight.js's full registry for the IDE and existing chat renderer.
const highlight = require.resolve('highlight.js');
const library = path.dirname(highlight);
const index = fs.readFileSync(highlight, 'utf8');
const imports = [...new Set([...index.matchAll(/require\('([^']+)'\)/g)].map(match => match[1]))];
const factories = [...imports, './index'].map(name => {
  const source = fs.readFileSync(path.join(library, name + '.js'), 'utf8');
  return `${JSON.stringify(name)}: (module, require) => {\n${source}\n}`;
});
sources.push(`(() => {
  const factories = {${factories.join(',\n')}};
  const cache = Object.create(null);
  function require(name) {
    if (!cache[name]) {
      const module = cache[name] = { exports: {} };
      factories[name](module, require);
    }
    return cache[name].exports;
  }
  window.hljs = require('./index');
})();`.replace(/<\/script/gi, '<\\/script'));
const css = fs.readFileSync(path.join(directory, 'xterm.css'), 'utf8') + '\n' +
  fs.readFileSync(path.join(library, '../styles/tokyo-night-dark.min.css'), 'utf8');
sources.push(`(() => {
  const style = document.createElement('style');
  style.textContent = ${JSON.stringify(css)};
  document.head.appendChild(style);
})();`.replace(/<\/script/gi, '<\\/script'));
fs.writeFileSync(output, `module.exports = ${JSON.stringify(sources)};\n`);
JS
