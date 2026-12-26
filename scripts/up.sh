#!/bin/bash
# Builds the auction's container and runs it until Ctrl+C. Needs podman or docker
# and nothing else: speech, a model and Kei are used when they are there.
#   PHONE=1           open it to the networks this computer is on, for the host's phone
#                     (1, on, yes or true; off, 0, no, false or nothing keeps it closed)
#   NEW=1             start a new auction; the old one is kept as a backup
#   PORT=8080         port on this computer
#   MODEL_URL, MODEL_NAME    an OpenAI-compatible server, such as http://127.0.0.1:8081/v1
#   SHOW=off          you run the auction; Pedro only answers
#   KEI_CREDENTIAL    file with a Kei runtime credential; none leaves Kei out
#   KEI_TOOLS=off     Kei only supplies the model and does not check Pi's tools
#   CONTAINER         podman or docker
set -eu
cd "$(dirname "$0")/.."
fail() { echo "$*" >&2; exit 1; }
on_off() { case "$1" in off | 0 | no | false) echo off ;; esac; }
case "${PHONE:-}" in
  1 | on | yes | true) phone=1 ;;
  "" | off | 0 | no | false) phone= ;;
  *) fail "PHONE=$PHONE is not clear. Use PHONE=1 to open the network, or leave PHONE out." ;;
esac
port=${PORT:-8080} image=${IMAGE:-candy-auctioneer}
name=${NAME:-candy-auctioneer}
speech_port=${SPEECH_PORT:-9931}
data=${DATA_DIR:-$PWD/data}
credential=${KEI_CREDENTIAL:-$HOME/.candy-auctioneer/kei.credential}
helpers=()

port_free() {
  command -v lsof >/dev/null || return 0
  if lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null; then
    fail "Port $port is in use. Close that program, or use another port: make up PORT=8090"
  fi
}

# people_open lists the addresses people use; the app cannot see them itself.
people_open() {
  published=127.0.0.1:$port
  [[ -n "$phone" ]] || return 0
  local wifi
  if command -v ipconfig >/dev/null; then
    wifi=$(ipconfig getifaddr "$(route -n get default 2>/dev/null | awk '/interface:/{print $2}')" 2>/dev/null || true)
  else
    wifi=$(hostname -I 2>/dev/null | awk '{print $1}')
  fi
  [[ -n "$wifi" ]] || fail "No Wi-Fi address found. Join the Wi-Fi, or start without PHONE=1."
  published+=,$wifi:$port
}

# in_container turns this computer's own address into the container's name for it.
in_container() { sed -E "s#^(https?://)(127\.0\.0\.1|localhost)([:/])#\1$1\3#" <<<"$2"; }

# find_model sets model_source: MODEL_URL first, then Kei, then a server on its
# usual port here. Without any there is no Pedro and there are no jokes.
find_model() {
  model_url=${MODEL_URL:-} model_name=${MODEL_NAME:-} model_source=none
  if [[ -n "$model_url" ]]; then
    model_source=url
  elif [[ "$credential" != none && -f "$credential" ]]; then
    model_source=kei
  elif curl --noproxy '*' -fsS --max-time 2 -o /dev/null http://127.0.0.1:8081/v1/models 2>/dev/null; then
    model_source=url model_url=http://127.0.0.1:8081/v1
  fi
}

speech_up() { curl --noproxy '*' -fsS --max-time 1 -o /dev/null "http://127.0.0.1:$speech_port/health" 2>/dev/null; }
# start_speech uses a running speech server, or starts one if the model is here.
start_speech() {
  [[ "${SPEECH:-}" != none ]] || return 1
  speech_up && return 0
  ./scripts/speech.sh installed || return 1
  echo "Starting the speech server"
  SPEECH_PORT=$speech_port ./scripts/speech.sh serve >"$data/speech-server.log" 2>&1 &
  local pid=$!
  helpers+=("$pid")
  for _ in $(seq 80); do
    speech_up && return 0
    kill -0 "$pid" 2>/dev/null || return 1
    sleep 0.25
  done
  return 1
}

stay_awake() {
  command -v caffeinate >/dev/null || return 0
  caffeinate -dims &
  helpers+=($!)
}

stop_helpers() {
  local pid
  for pid in ${helpers[@]+"${helpers[@]}"}; do kill "$pid" 2>/dev/null || true; done
  wait 2>/dev/null || true
}


engine=${CONTAINER:-}
if [[ -z "$engine" ]]; then
  for try in podman docker; do
    if command -v "$try" >/dev/null && "$try" info >/dev/null 2>&1; then engine=$try; break; fi
  done
fi
[[ -n "$engine" ]] || fail "Neither podman nor docker is running. Start one, for example: podman machine start"
if [[ "$("$engine" --version)" == *podman* ]]; then
  mac=host.containers.internal
  # Files the container writes in data/ stay yours.
  extra=(--userns=keep-id:uid=1000,gid=1000)
else
  mac=host.docker.internal
  extra=(--add-host=host.docker.internal:host-gateway)
fi
port_free
if "$engine" container inspect "$name" >/dev/null 2>&1; then
  fail "An auction is already running here, in the container $name. Stop it with Ctrl+C in its window first."
fi
people_open
"$engine" build -t "$image" .

if [[ -n "$phone" ]]; then
  # Every network this computer is on: podman cannot publish one port twice.
  extra+=(-p "$port:8080")
else
  extra+=(-p "127.0.0.1:$port:8080")
fi
mkdir -p "$data" cache/voice
find_model
case "$model_source" in
url)
  echo "Model: $model_url"
  extra+=(-e "MODEL_URL=$(in_container "$mac" "$model_url")" -e "MODEL_NAME=$model_name")
  # A credential you name yourself still guards the tools.
  if [[ -n "${KEI_CREDENTIAL:-}" && "$credential" != none ]]; then
    [[ -f "$credential" ]] || fail "KEI_CREDENTIAL: there is no file $credential"
    extra+=(-v "$credential:/app/kei.credential:ro")
  fi
  ;;
kei)
  echo "Model: asking Kei"
  extra+=(-v "$credential:/app/kei.credential:ro")
  ;;
esac

run=$(mktemp -d)
trap 'stop_helpers; rm -rf "$run"' EXIT
trap : INT TERM HUP # the container gets the signal too, then this script goes on to clean up
if start_speech; then extra+=(-e "SPEECH_URL=http://$mac:$speech_port"); fi
stay_awake

echo "Press Ctrl+C here to stop. The auction is saved in $data."
result=0
"$engine" run --rm --init --name "$name" --cidfile "$run/id" --log-driver none --read-only --tmpfs /tmp \
  --cap-drop ALL --security-opt no-new-privileges \
  -v "$data:/app/data" -v "$PWD/cache/voice:/app/cache/voice" \
  -e "PUBLISHED=$published" -e "CONTAINER_HOST=$mac" -e "NEW=${NEW:-}" \
  -e "SHOW=$(on_off "${SHOW:-}")" -e "KEI_TOOLS=$(on_off "${KEI_TOOLS:-}")" \
  "${extra[@]}" "$image" &
wait $! || result=$?
# A signal ends the wait early. Give the container time to save and stop: only the
# one this run made, never another with the same name.
if [[ -s "$run/id" ]]; then "$engine" stop -t 5 "$(<"$run/id")" >/dev/null 2>&1 || true; fi
exit "$result"
