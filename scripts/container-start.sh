#!/bin/bash
# Runs inside the container: finds the model, then becomes the auction app.
# scripts/up.sh on the Mac sets the variables. Nothing here may stop the
# auction, except a list or a log that cannot be read.
set -u
cd "$(dirname "$0")/.."

credential=kei.credential

# kei runs kei-proxy, which takes its credential only from the environment. The
# inner shell reads the file as it turns into kei-proxy, so the credential is in the
# environment of that one short-lived process: not this shell's, not timeout's.
kei() {
  KEI_RUNTIME_CONTROL_PLANE_URL=${KEI_RUNTIME_CONTROL_PLANE_URL:-https://app.haikeilabs.com} \
    KEI_RUNTIME_STATE_DIR=/tmp/kei KEI_PROXY_MODEL_CREDENTIAL_IN_LISTINGS=false \
    timeout 15 bash -c 'KEI_RUNTIME_TOKEN=$(<"$0") exec kei-proxy "$@"' "$credential" "$@" 2>/dev/null
}

# ask_kei gets the address and name of the model from the Kei profile, never a key.
ask_kei() {
  local profile found
  # A new credential has to register once before Kei answers it.
  if ! profile=$(kei model profile --metadata-only) &&
    ! { kei runtime bootstrap >/dev/null && profile=$(kei model profile --metadata-only); }; then
    echo "Kei gave no model profile. Is one assigned to this agent, and is Kei reachable?" >&2
    return 1
  fi
  if ! found=$(node -e '
    const { endpoint, default_model: model, auth_type: auth } = JSON.parse(process.argv[1]);
    const { protocol, username, password, href } = new URL(endpoint);
    if (auth !== "none" || !/^https?:$/.test(protocol) || username || password || !/^[^ -]\S*$/.test(model)) process.exit(1);
    console.log(href.replace(/\/$/, "") + " " + model);
  ' "$profile" 2>/dev/null); then
    echo "The Kei model profile cannot be used here. It needs an endpoint, a model and auth type none." >&2
    return 1
  fi
  MODEL_URL=${found% *} MODEL_NAME=${found##* }
}

if [[ -z "${MODEL_URL:-}" && -r "$credential" ]] && ask_kei; then
  echo "Model $MODEL_NAME, from the Kei profile"
fi

own() { if [[ -s "data/party-$1.csv" ]]; then echo "data/party-$1.csv"; else echo "$1.csv"; fi; }
args=(-addr 0.0.0.0:8080 -published "${PUBLISHED:-127.0.0.1:8080}" -log data/party.jsonl
  -players "$(own players)" -prizes "$(own prizes)")
[[ -z "${NEW:-}" ]] || args+=(-new)
if [[ -n "${MODEL_URL:-}" ]]; then
  args+=(-model-url "$MODEL_URL" -pi)
  [[ -z "${MODEL_NAME:-}" ]] || args+=(-model "$MODEL_NAME")
else
  echo "No model: no jokes and no Ask Pedro. Everything else works."
fi
if [[ -n "${SPEECH_URL:-}" ]]; then
  args+=(-stt-url "$SPEECH_URL" -container-host "$CONTAINER_HOST")
else
  echo "No speech server: no microphone. Tap Names on the phone to take bids."
fi
exec ./candy-auctioneer "${args[@]}"
