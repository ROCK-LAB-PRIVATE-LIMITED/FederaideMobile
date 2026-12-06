#!/usr/bin/env bash
set -euo pipefail

output="$1"
temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT
urls=(
    'https://cdn.jsdelivr.net/npm/dompurify@3.2.6/dist/purify.min.js'
    'https://cdn.jsdelivr.net/npm/katex@0.16.11/dist/katex.min.js'
    'https://cdn.jsdelivr.net/npm/katex@0.16.11/dist/contrib/auto-render.min.js'
    'https://cdnjs.cloudflare.com/ajax/libs/highlight.js/11.9.0/highlight.min.js'
    'https://cdn.jsdelivr.net/npm/marked@12.0.2/marked.min.js'
    'https://cdn.jsdelivr.net/npm/marked-katex-extension@5.1.2/lib/index.umd.js'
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
const css = fs.readFileSync(path.join(directory, 'xterm.css'), 'utf8');
sources.push(`(() => {
  const style = document.createElement('style');
  style.textContent = ${JSON.stringify(css)};
  document.head.appendChild(style);
})();`.replace(/<\/script/gi, '<\\/script'));
fs.writeFileSync(output, `module.exports = ${JSON.stringify(sources)};\n`);
JS
