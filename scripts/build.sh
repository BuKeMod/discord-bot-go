#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
command -v go >/dev/null || { echo 'Install Go 1.26+ on the build machine first.' >&2; exit 1; }
build_os="${GOOS:-linux}"
build_arch="${GOARCH:-$(go env GOHOSTARCH)}"
GOOS="$(go env GOHOSTOS)" GOARCH="$(go env GOHOSTARCH)" \
  go run ./cmd/botdev build -os "$build_os" -arch "$build_arch"
