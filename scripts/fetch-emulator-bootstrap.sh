#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
checksum=$(<"$root/scripts/termux-x86_64.sha256")
cache="$root/.android-toolchain"
asset="$cache/bootstrap-x86_64.zip"
release='bootstrap-2026.02.12-r1%2Bapt.android-7'
url="https://github.com/termux/termux-packages/releases/download/$release/bootstrap-x86_64.zip"

verify() {
    node - "$1" "$checksum" <<'JS'
const fs = require('node:fs');
const { createHash } = require('node:crypto');
const [file, expected] = process.argv.slice(2);
const hash = createHash('sha256').update(fs.readFileSync(file)).digest('hex');
if (hash !== expected) process.exitCode = 1;
JS
}

if [[ ! -f "$asset" ]] || ! verify "$asset"; then
    mkdir -p "$cache"
    download=$(mktemp "$cache/.bootstrap-x86_64.XXXXXX")
    trap 'rm -f "$download"' EXIT
    curl --fail --location --silent --show-error --retry 3 --output "$download" "$url"
    if ! verify "$download"; then
        echo "The x86-64 Termux bootstrap did not match its pinned checksum." >&2
        exit 1
    fi
    mv -f "$download" "$asset"
fi

printf '%s\n' "$asset"
