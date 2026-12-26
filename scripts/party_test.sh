#!/bin/bash
# No network, real app, model, or real data directory.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap '/bin/rm -rf "$tmp"' EXIT
mkdir -p "$tmp"/{bin,scripts,data,cache/voice}
cp scripts/party.sh scripts/speech.sh scripts/phone.sh "$tmp/scripts/"
cp Makefile "$tmp/"
cd "$tmp"
for tool in bash dirname mkdir sleep; do /bin/ln -s "$(command -v "$tool")" "bin/$tool"; done
export PATH="$tmp/bin"
unset PHONE
printf 'sample\n' > data/party-prizes.csv
printf 'sample\n' > players.csv
export SPEECH_MODEL_DIR="$tmp/speech"
mkdir -p speech
for f in LFM3-Audio-2B-Q4_K_M.gguf mmproj-LFM3-Audio-2B-Q8_0.gguf; do : > "speech/$f"; done
printf 'saved\n' > data/party.jsonl
: > cache/voice/test.wav
/bin/cat > bin/go <<'STUB'
#!/bin/bash
[[ "$*" == "build -o candy-auctioneer ." ]]
STUB
/bin/cat > bin/lsof <<'STUB'
#!/bin/bash
[[ -f taken ]] || exit 1
echo "OtherApp 1234 TCP *:8080 (LISTEN)"
STUB
/bin/cat > bin/curl <<'STUB'
#!/bin/bash
[[ "$*" == *"http://127.0.0.1:9931/health" && ( -f healthy || -f shared ) ]]
STUB
/bin/cat > bin/llama-server <<'STUB'
#!/bin/bash
echo "$*" > speech.args
[[ ! -f failed ]] || exit 1
trap 'echo stopped > speech.stopped; /bin/rm -f healthy; exit 0' TERM
echo $$ > speech.pid
: > healthy
while true; do sleep 0.05; done
STUB
/bin/cat > bin/caffeinate <<'STUB'
#!/bin/bash
echo $$ > awake.pid
echo "$*" > awake.args
exec sleep 60
STUB
/bin/cat > candy-auctioneer <<'STUB'
#!/bin/bash
echo "$*" > app.args
for _ in 1 2 3 4 5 6 7 8 9 10; do sleep 0.1; [[ ! -s awake.args ]] || break; done # on a busy Mac
if [[ -f interrupt ]]; then
  trap 'echo stopped > app.stopped; exit 0' TERM
  kill -INT "$PPID"
  while true; do sleep 0.05; done
fi
STUB
/bin/cat > scripts/pi.sh <<'STUB'
#!/bin/bash
[[ "$*" == --check && ! -f nopi ]]
STUB
/bin/chmod +x scripts/pi.sh bin/go bin/lsof bin/curl bin/llama-server bin/caffeinate candy-auctioneer
check() { /usr/bin/grep -Fq -- "$1" "$2" || { echo "Missing $1 in $2"; exit 1; }; }
launch() { /usr/bin/make "$1" >output 2>&1 || { /bin/cat output; return 1; }; }
launch party
check '-phone -addr 127.0.0.1:8080 -players players.csv -prizes data/party-prizes.csv -log data/party.jsonl' app.args
check '-stt-url http://127.0.0.1:9931' app.args
check '-model-url http://127.0.0.1:8081/v1 -model qwen3.8-27b' app.args
check 'LFM3-Audio-2B-Q4_K_M.gguf --mmproj' speech.args
check '--host 127.0.0.1 --port 9931 -ngl 99 -c 8192 -np 2' speech.args
check '-dims' awake.args
[[ $(<app.args) == *" -pi "* ]]
[[ $(<app.args) != *-new* && -f speech.stopped && ! -e healthy ]]
stopped() {
  if kill -0 "$(<"$1")" 2>/dev/null; then echo "Process still running: $1"; exit 1; fi
}
stopped awake.pid
stopped speech.pid
/bin/rm speech.stopped
: > interrupt
result=0
./scripts/party.sh practice >output 2>&1 || result=$?
[[ "$result" == 130 && -f app.stopped && -f speech.stopped ]]
stopped awake.pid
stopped speech.pid
/bin/rm interrupt speech.args speech.stopped app.args
if launch party-new <<<no >/dev/null; then exit 1; fi
[[ ! -e app.args && ! -e speech.args && $(<data/party.jsonl) == saved ]]
: > shared
launch party-new <<<yes
check '-log data/party.jsonl' app.args
check '-new' app.args
[[ ! -f speech.args && -f shared ]]
launch practice
check '-log data/practice.jsonl' app.args
check '-new' app.args
# The phone's network is open without PHONE, and closed when you say so.
for mode in practice party; do
  for word in 1 on yes true; do PHONE=$word launch $mode; check '-phone -addr 127.0.0.1:8080' app.args; done
  for word in "" off 0 no false; do
    PHONE=$word launch $mode
    check '-addr 127.0.0.1:8080' app.args
    [[ $(<app.args) != *-phone* ]] || { echo "PHONE=$word opened the network in $mode"; exit 1; }
  done
  /bin/rm app.args
  if PHONE=maybe launch $mode >/dev/null; then exit 1; fi
  check 'is not clear' output
  [[ ! -e app.args ]]
done
: > nopi
launch practice
check 'Ask Pedro is off' output
[[ $(<app.args) != *-pi* ]]
/bin/rm nopi
AUCTION_PI=0 launch practice
[[ $(<app.args) != *-pi* ]]
echo rehearsal > data/practice.jsonl
launch practice-resume
check '-log data/practice.jsonl' app.args
[[ $(<app.args) != *-new* && $(<app.args) != *party.jsonl* ]]
[[ $(<data/practice.jsonl) == rehearsal && $(<data/party.jsonl) == saved ]]
/bin/rm shared app.args
: > taken
if launch party >/dev/null; then exit 1; fi
check OtherApp output
[[ ! -e app.args && ! -e speech.args ]]
/bin/rm taken
: > failed
launch party
check 'Microphone unavailable' output
[[ $(<app.args) != *-stt-url* ]]
/bin/rm failed bin/llama-server cache/voice/test.wav
launch party
check 'Microphone unavailable' output
check 'No voice clips' output
[[ $(<app.args) != *-stt-url* ]]
/bin/rm data/party-prizes.csv
if launch practice >/dev/null; then exit 1; fi
check 'Missing or empty list: prizes.csv' output
launch party # a saved auction has its own lists
printf 'sample\n' > prizes.csv
printf 'mine\n' > data/party-players.csv
MODEL_URL=http://127.0.0.1:7000/v1 MODEL_NAME=other PORT=8099 launch practice
check '-addr 127.0.0.1:8099 -players data/party-players.csv -prizes prizes.csv' app.args
check '-model-url http://127.0.0.1:7000/v1 -model other' app.args
/bin/rm candy-auctioneer
if ./scripts/party.sh party >output 2>&1; then exit 1; fi
check 'app is missing' output
echo "Party launcher checks passed"
