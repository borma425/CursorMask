#!/bin/sh
set -eu

version=${1:-}
repository=${2:-}
output=${3:-release}

if ! printf '%s\n' "$version" | grep -Eq '^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$' ||
   ! printf '%s\n' "$repository" | grep -Eq '^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9][A-Za-z0-9._-]{0,99}$'; then
    printf 'Usage: %s VERSION OWNER/REPO [OUTPUT_DIRECTORY]\n' "$0" >&2
    exit 2
fi

cd -- "$(dirname -- "$0")"
mkdir -p -- "$output"
flags="-s -w -X main.setupVersion=$version -X main.updateRepository=$repository"
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="$flags" -o "$output/CCursor-Setup-Linux-x64" .
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-H=windowsgui $flags" -o "$output/CCursor-Setup-x64.exe" .
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-H=windowsgui $flags" -o "$output/CCursor-Setup-arm64.exe" .
printf 'Built Cursor++ Setup %s for %s. Upload the three executables to release v%s.\n' "$version" "$repository" "$version"
