# Hop

Hop is a native Go/MyGo desktop client for mihomo. `arch_test.go` enforces
`handler → service → repository`, data-only models and Hop UI controls.
Web design guidance applies to the site in `docs/`.

## Outcome and acceptance

- For changes, identify the observable result, what must stay unchanged and a check for each. Resolve routine details from the repo. Flag assumptions contradicted by evidence.
- Bugs need a safe before/after reproduction. Exercise the main path and a relevant failure for features. Compare identical inputs for refactors.
- Inspect changed native screens with sample data. See `TestShots` in `internal/handler/shots_test.go` for isolated captures across locales and themes.
- For code changes, also run `scripts/verify.sh`. Report the outcome, evidence and relevant failures or skips. Never weaken checks to claim success.

## Persistent work (opt-in)

For verifiable long tasks, the user can send `/goal <result>. Preserve <boundary>. Pass when <check + expected result>.` or run `scripts/hop-goal.sh 'result' 'acceptance' 'constraints'`.

Continue within scope and permissions. On failure, use the evidence to try a different approach and recheck. Keep completed work when steered. Update at milestones or changes of direction. Stop on verified success or the user's limit. If blocked, finish independent work and name the unmet check and missing input.

## Safety

- Never disturb the user's running proxy or other Clash clients.
- Never run `sudo`, `launchctl`, `networksetup`, or admin elevation, and never enable real system proxy, TUN, or `HOP_WINDOWS_TUN_E2E=1` in tests.
- Never kill processes by name or port.
- Never log, print, or expose subscription URLs/credentials or the user's public exit IP.
- Never push or rewrite git history unless asked.
