#!/usr/bin/env bash
# Run in the embedded Termux shell against the installed packages.
set -u

case "${1:-all}" in
    node|go|zig) tools=("$1") ;;
    all) tools=(node go zig) ;;
    *) printf 'Usage: bash %s [node|go|zig|all]\n' "$0" >&2; exit 2 ;;
esac

work=$(mktemp -d) || exit 1
trap 'rm -rf -- "$work"' EXIT

check_node() {
    cat > package.json <<'EOF' || exit 1
{"name":"federaide-toolchain-smoke","version":"1.0.0","private":true,"scripts":{"smoke":"node smoke.cjs 'two words'"}}
EOF
    cat > smoke.cjs <<'EOF' || exit 1
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
assert.deepEqual(process.argv.slice(2), ['two words']);
assert.equal(execFileSync(process.execPath, ['-e', 'process.stdout.write(process.argv[1])', 'child argument'],
    { encoding: 'utf8' }), 'child argument');
EOF
    node --version && npm --version && npm run --silent smoke
}

check_go() {
    cat > main.go <<'EOF' || exit 1
package main

import (
    "fmt"
    "os"
    "path/filepath"
)

func main() {
    if len(os.Args) != 3 || os.Args[1] != "two words" || os.Args[2] != "last" {
        panic(fmt.Sprintf("unexpected argv: %q", os.Args))
    }
    path, err := os.Executable()
    if err != nil || filepath.Base(path) != filepath.Base(os.Args[0]) {
        panic(fmt.Sprintf("unexpected executable: %q (%v)", path, err))
    }
}
EOF
    cat > cgo.go <<'EOF' || exit 1
package main

// static int smoke(void) { return 42; }
import "C"

func init() {
    if C.smoke() != 42 {
        panic("unexpected cgo result")
    }
}
EOF
    export GOTOOLCHAIN=local GOPROXY=off
    go version && go env GOROOT && go tool compile -V=full &&
        CGO_ENABLED=0 go build -o smoke-go main.go && ./smoke-go 'two words' last &&
        CGO_ENABLED=0 go run main.go 'two words' last &&
        CGO_ENABLED=1 go build -o smoke-go-cgo main.go cgo.go && ./smoke-go-cgo 'two words' last
}

check_zig() {
    printf 'pub fn main() void {}\n' > smoke.zig || exit 1
    zig version && zig build-exe smoke.zig -femit-bin=smoke-zig && ./smoke-zig && zig run smoke.zig
}

status=0
for tool in "${tools[@]}"; do
    printf '\n%s\n' "$tool"
    if (cd "$work" && "check_$tool"); then
        printf '%s passed\n' "$tool"
    else
        printf '%s failed\n' "$tool" >&2
        status=1
    fi
done
exit "$status"
