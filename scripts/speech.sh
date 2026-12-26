#!/bin/bash
# The speech model, LFM3-Audio-2B, on this Mac with llama.cpp. It hears the bids
# and speaks for the auctioneer.
#   scripts/speech.sh install   download the model (1.4 GB) and check it
#   scripts/speech.sh installed is it there?
#   scripts/speech.sh serve     run the server on 127.0.0.1:9931 until stopped
set -eu
fail() { echo "$*" >&2; exit 1; }
revision=02355c1a141e464a064f2ab2c276638dbcb7f38a
repo=https://huggingface.co/LiquidAI/LFM3-Audio-2B-GGUF/resolve/$revision
dir=${SPEECH_MODEL_DIR:-$HOME/.cache/candy-auctioneer/lfm3-audio-2b-${revision:0:8}}
model=LFM3-Audio-2B-Q4_K_M.gguf
projector=mmproj-LFM3-Audio-2B-Q8_0.gguf
files="$model 9a773289bd321ed879cd3a76545f6aca506e403851a45fb315420aee45625be2
$projector 2b6648b1fd48af16aa0877b0592b144d15070783673e038a379fdbc51d40e365"

sum_ok() { [[ "$(shasum -a 256 "$1" | cut -d' ' -f1)" == "$2" ]]; }

case "${1:-}" in
install)
  mkdir -p "$dir"
  while read -r name sum; do
    if [[ -f "$dir/$name" ]] && sum_ok "$dir/$name" "$sum"; then
      echo "$name: here, checksum right"
      continue
    fi
    echo "$name: downloading"
    # A download that was cut off goes on where it stopped.
    curl -fL --retry 3 --progress-bar -C - -o "$dir/$name.part" "$repo/$name" ||
      fail "The download stopped. Run this again and it goes on from there."
    if ! sum_ok "$dir/$name.part" "$sum"; then
      mv "$dir/$name.part" "$dir/$name.wrong"
      fail "$name has the wrong checksum, so it is not used. Run this again."
    fi
    mv "$dir/$name.part" "$dir/$name"
    echo "$name: checksum right"
  done <<<"$files"
  command -v llama-server >/dev/null && command -v llama-tts >/dev/null || fail "Now install llama.cpp: brew install llama.cpp"
  echo "The speech model is ready in $dir"
  ;;
installed) [[ -f "$dir/$model" && -f "$dir/$projector" ]] && command -v llama-server >/dev/null ;;
serve)
  "$0" installed || fail "The speech model or llama.cpp is missing. Run make speech-model first."
  # Two places: a bidder is heard while Pedro's next line is being made.
  exec llama-server -m "$dir/$model" --mmproj "$dir/$projector" --host 127.0.0.1 --port "${SPEECH_PORT:-9931}" -ngl 99 -c 8192 -np 2
  ;;
*) fail "usage: scripts/speech.sh install|installed|serve" ;;
esac
