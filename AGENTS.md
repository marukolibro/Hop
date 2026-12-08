# Hop

Go native desktop client for mihomo using MyGo (`ui` package).

## Safety
- Never disturb the user's running proxy or other Clash clients.
- Never run `sudo`, `launchctl`, `networksetup`, or admin elevation, and never enable real system proxy, TUN, or `HOP_WINDOWS_TUN_E2E=1` in tests.
- Never kill processes by name or port.
- Never log, print, or expose subscription URLs/credentials or the user's public exit IP.

## Checks & Git
- Verify with `gofmt -l .`, `go vet ./...`, `go tool mygo vet .`, `go tool mygo i18n check`, and `go test ./...`.
- Never push or rewrite git history unless asked.
