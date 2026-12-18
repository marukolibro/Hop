#!/bin/sh
# Start one interactive Codex session with native persistent reasoning.
set -eu

usage() {
	cat <<'EOF'
Usage: scripts/hop-goal.sh 'outcome' 'check and expected result' ['constraints or deadline']

Use only for verifiable work. Persistent mode can consume substantially more tokens.
Example:
  scripts/hop-goal.sh 'Verify Hop layer boundaries' \
    'go test . -run ^TestArchitectureLayerBoundaries$ -count=1 passes' 'Read only'
EOF
}

case "${1:-}" in
-h|--help) usage; exit 0 ;;
esac
if [ "$#" -lt 2 ] || [ "$#" -gt 3 ]; then
	usage >&2
	exit 2
fi
for field in "$@"; do
	case "$field" in
	*[![:space:]]*) ;;
	*) usage >&2; exit 2 ;;
	esac
done

root=$(cd "$(dirname "$0")/.." && pwd)
prompt="Outcome
$1

Acceptance
$2"
if [ "$#" -eq 3 ]; then
	prompt="$prompt

Constraints
$3"
fi

exec codex --cd "$root" --model gpt-6.3-astra \
	--config 'model_reasoning_effort="persistent"' "$prompt"
