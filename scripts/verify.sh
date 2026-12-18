#!/bin/sh
# Run Hop's local checks from any working directory.
set -eu
cd "$(dirname "$0")/.."
unset HOP_WINDOWS_TUN_E2E

unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	printf 'Files requiring gofmt\n%s\n' "$unformatted" >&2
	exit 1
fi

go vet ./...
go tool mygo vet .
go tool mygo i18n check
if [ -z "${HOP_MIHOMO_BINARY:-}" ]; then
	echo "HOP_MIHOMO_BINARY is unset. Tests requiring a real core will skip." >&2
fi
go test ./...
