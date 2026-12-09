#!/usr/bin/env bash
# Cross-compiles every Go Lambda to bin/<name>/bootstrap (provided.al2023, arm64).
# `npx ampx sandbox` does this automatically through amplify/functions/go-function.ts.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT/backend-go"
for dir in cmd/lambda/*/; do
  name=$(basename "$dir")
  GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags lambda.norpc -trimpath -ldflags="-s -w" -o "$ROOT/bin/$name/bootstrap" "./$dir"
  printf '%-24s %s\n' "$name" "$(du -h "$ROOT/bin/$name/bootstrap" | cut -f1)"
done
