#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
files=$(gofmt -l cmd internal)
if [[ -n "$files" ]]; then
  printf 'Run gofmt on:\n%s\n' "$files" >&2
  exit 1
fi
GOOS=windows GOARCH=amd64 go vet ./...
GOOS=windows GOARCH=amd64 go build ./...
if [[ "$(go env GOOS)" == windows ]]; then
  CGO_ENABLED=1 go test -race ./...
else
  go test -race ./internal/tunnel ./internal/langcatalog ./internal/launch
  printf 'Windows-only runtime tests require Windows.\n'
fi