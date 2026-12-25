#!/bin/bash
# Makes the computer-voice recordings for evals/mic and make e2e, from the names
# in players.csv. Every clip goes straight into a file: nothing is ever played.
#   scripts/mic-clips.sh [players.csv]
set -eu
cd "$(dirname "$0")/.."
players=${1:-players.csv}
command -v say >/dev/null || { echo "This needs the Mac's say command." >&2; exit 1; }
[[ -r "$players" ]] || { echo "Cannot read $players." >&2; exit 1; }
out=evals/mic/wav talk=evals/mic/chatter
/bin/rm -rf "$out" "$talk"
mkdir -p "$out" "$talk"
speak() { say -v "$1" -o "$2" --file-format=WAVE --data-format=LEI16@16000 -- "$3"; }
count=0
while IFS=, read -r name _; do
  [[ "$name" != name && -n "$name" ]] || continue
  for voice in Daniel Samantha Karen Junior; do
    speak "$voice" "$out/$voice-bare-$name.wav" "$name!"
  done
  speak Daniel "$out/Daniel-twenty-$name.wav" "$name, twenty dollars!"
  speak Samantha "$out/Samantha-its-$name.wav" "It's $name!"
  count=$((count + 1))
done < <(tr -d '\r' <"$players")
# Two people who talk through the calls. The parts have room for a name between.
speak Samantha "$talk/a-before.wav" "No,"
speak Samantha "$talk/a-after.wav" "you had it last time. Put the blue bowl by the window, and tell them the pie is almost ready."
speak Daniel "$talk/b-before.wav" "Did you see what"
speak Daniel "$talk/b-after.wav" "got? I thought it was going to rain all day, but look at that sky."
speak Samantha "$talk/a.wav" "No, you had it last time. Put the blue bowl by the window, and tell them the pie is almost ready."
speak Daniel "$talk/b.wav" "Did you see what they got? I thought it was going to rain all day, but look at that sky."
echo "Made clips for $count names in $out and $talk. None of them was played."
