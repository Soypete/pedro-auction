#!/bin/bash
# Runs Pi. For the app it is Pedro; typed by a person (make pi) it can only look
# at the auction that is already open. Extra arguments go to pi.
set -eu
cd "$(dirname "$0")/.."
root=$PWD
fail() { echo "$*" >&2; exit 1; }

export AUCTION_URL=${AUCTION_URL:-http://127.0.0.1:8080}
export MODEL_URL=${MODEL_URL:-http://127.0.0.1:8081/v1}
export MODEL_NAME=${MODEL_NAME:-qwen3.8-27b}

# PI_BIN wins, then the pinned copy from make pi-install, then pi on the PATH.
pi=${PI_BIN:-$root/pi/node_modules/.bin/pi}
[[ -x "$pi" ]] || pi=$(command -v pi || true)
[[ -n "$pi" ]] || fail "Pi is not installed. Run make pi-install. The auction and the phone work without it."
# party.sh asks first whether Pi can run at all, so a broken one is left out.
if [[ "${1:-}" == --check ]]; then
  PI_OFFLINE=1 PI_TELEMETRY=0 perl -e 'alarm 5; exec @ARGV' "$pi" --version >/dev/null 2>&1 || fail "Pi does not start."
  exit 0
fi
# With arguments the auction app or a test runs this, and knows where it is.
if (( $# == 0 )); then
  curl --noproxy '*' -fsS --max-time 3 -o /dev/null "$AUCTION_URL/host" 2>/dev/null ||
    fail "No auction is running at $AUCTION_URL. Start make practice or make party first."
fi

# A separate Pi home, so personal settings, logins and extensions stay out.
home=${AUCTION_PI_HOME:-$root/data/pi}
mkdir -p "$home/empty"
export PI_CODING_AGENT_DIR=$home PI_OFFLINE=1 PI_TELEMETRY=0
tools=$(sed -n 's/^ *{"name": "\([a-z_]*\)".*/\1/p' pi/tools.json | paste -sd, -)
cd "$home/empty"
exec "$pi" --no-session --offline --no-approve \
  --no-extensions --no-skills --no-prompt-templates --no-themes --no-context-files --no-mcp \
  --no-builtin-tools --tools "$tools" --extension "$root/pi/extension.ts" \
  --system-prompt "You help the host of a candy auction." \
  --provider auction --model "$MODEL_NAME" --thinking low "$@"
