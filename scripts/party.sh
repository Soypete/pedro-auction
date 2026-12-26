#!/bin/bash
# Runs the auction directly on this Mac, without a container: make practice and
# make party. Pi then runs as an ordinary program with only the auction's tools,
# not in a sandbox. Compatible with the Bash shipped on macOS.
#   MODEL_URL, MODEL_NAME   the model for Pedro and the jokes
#   AUCTION_PI=0            leave Pedro out
#   PHONE=off               only this Mac can open the pages. Without PHONE the host's
#                           phone can: this opens the networks the Mac is on
#   PORT, SPEECH_PORT       other ports
set -eu
cd "$(dirname "$0")/.."

fail() { echo "$*" >&2; exit 1; }
. scripts/phone.sh
if phone_open "${PHONE-1}"; then phone=(-phone); else phone=(); fi # open unless you say off
mode=${1:-party}
port=${PORT:-8080}
# Your own lists win over the samples.
own() { if [[ -s "data/party-$1.csv" ]]; then echo "data/party-$1.csv"; else echo "$1.csv"; fi; }
prizes=$(own prizes) players=$(own players)
mkdir -p data
log=data/party.jsonl
case "$mode" in
  practice|practice-resume) log=data/practice.jsonl ;;
  party|party-new) ;;
  *) fail "Use make practice, make practice-resume, make party or make party-new." ;;
esac

command -v lsof >/dev/null || fail "Cannot check port $port. The lsof program is missing."
if owner=$(lsof -nP +c 0 -iTCP:"$port" -sTCP:LISTEN); then
  fail "Port $port is already in use. Close the other app or use the running auction.
$owner"
fi
[[ -x ./candy-auctioneer ]] || fail "The auction app is missing. Run make build first."
for list in "$prizes" "$players"; do
  [[ -s "$list" && -r "$list" ]] || [[ "$mode" != practice && -s "$log" ]] || fail "Missing or empty list: $list"
done
shopt -s nullglob
clips=(cache/voice/*.wav)
if (( ${#clips[@]} == 0 )); then
  echo "No voice clips yet (make voices). Use the TV and call bids aloud." >&2
fi
if [[ "$mode" == party-new && -e "$log" ]]; then
  echo "A party is already saved. Starting fresh will move it to a backup."
  printf 'Type yes to start over, or press Return to cancel: '
  if ! IFS= read -r answer || [[ "$answer" != yes ]]; then
    fail "Cancelled. Run make party to resume."
  fi
fi

app_pid= awake_pid= speech_pid=
stop_child() {
  [[ -n "$1" ]] || return 0
  if kill -TERM "$1" 2>/dev/null; then
    local deadline=$((SECONDS + 4))
    while kill -0 "$1" 2>/dev/null; do
      if (( SECONDS >= deadline )); then
        kill -KILL "$1" 2>/dev/null || true
        break
      fi
      sleep 0.1
    done
  fi
  wait "$1" 2>/dev/null || true
}
cleanup() {
  trap '' INT TERM HUP
  stop_child "$app_pid"
  stop_child "$awake_pid"
  stop_child "$speech_pid"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

speech_port=${SPEECH_PORT:-9931}
base=http://127.0.0.1:$speech_port
healthy() { curl --noproxy '*' -fsS --max-time 1 "$base/health" >/dev/null 2>&1; }
start_speech() {
  if healthy; then
    echo "Using the speech server already running on port $speech_port."
    return 0
  fi
  ./scripts/speech.sh installed || return 1
  echo "Starting the microphone's speech server..."
  SPEECH_PORT=$speech_port ./scripts/speech.sh serve >data/speech-server.log 2>&1 &
  speech_pid=$!
  local until_time=$((SECONDS + 20))
  while (( SECONDS < until_time )) && kill -0 "$speech_pid" 2>/dev/null; do
    if healthy; then return 0; fi
    sleep 0.25
  done
  stop_child "$speech_pid"
  speech_pid=
  return 1
}

export MODEL_URL=${MODEL_URL:-http://127.0.0.1:8081/v1} MODEL_NAME=${MODEL_NAME:-qwen3.8-27b}
args=(${phone[@]+"${phone[@]}"} -addr "127.0.0.1:$port" -players "$players" -prizes "$prizes" -log "$log" -model-url "$MODEL_URL" -model "$MODEL_NAME")
if [[ "$mode" == practice || "$mode" == party-new ]]; then args+=(-new); fi
# Pedro is an extra. AUCTION_PI=0 make party leaves it out.
if [[ "${AUCTION_PI:-1}" == 0 ]]; then
  :
elif ./scripts/pi.sh --check; then
  args+=(-pi)
else
  echo "Ask Pedro is off. Everything else works as usual." >&2
fi
if start_speech; then
  args+=(-stt-url "$base")
else
  echo "Microphone unavailable. The auction will continue. Tap Names to take bids." >&2
fi
if command -v caffeinate >/dev/null; then
  caffeinate -dims &
  awake_pid=$!
else
  echo "Cannot keep the laptop awake automatically. Keep it plugged in and awake." >&2
fi
echo "Starting $mode with $log. Press Ctrl+C here to stop."
./candy-auctioneer "${args[@]}" &
app_pid=$!
result=0
wait "$app_pid" || result=$?
app_pid=
exit "$result"
