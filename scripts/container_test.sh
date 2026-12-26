#!/bin/bash
# The container's start script and launcher against stand-ins: no container, no
# network, no Kei account and no model.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap '/bin/rm -rf "$tmp"' EXIT
mkdir -p "$tmp"/{bin,scripts,home}
cp scripts/{container-start,up,speech,phone}.sh "$tmp/scripts/"
cd "$tmp"
unset MODEL_URL MODEL_NAME KEI_CREDENTIAL PHONE NEW PORT CONTAINER IMAGE NAME DATA_DIR SPEECH
export PATH="$tmp/bin:$PATH" HOME="$tmp/home" SPEECH_MODEL_DIR="$tmp/none" LOG="$tmp"
fail() { echo "FAIL: $*"; cat output 2>/dev/null; exit 1; }
has() { grep -Fq -- "$1" "$2" || fail "no '$1' in $2: $(cat "$2")"; }
hasnt() { ! grep -Fq -- "$1" "$2" || fail "'$1' in $2"; }

cat > candy-auctioneer <<'STUB'
#!/bin/bash
echo "$*" > "$LOG/app.args"; env > "$LOG/app.env"
STUB
cat > bin/timeout <<'STUB'
#!/bin/bash
{ env; echo "$*"; } >> "$LOG/timeout.seen"
shift; exec "$@"
STUB
# A stand-in for kei-proxy: it knows one credential, and answers only after a
# first bootstrap, as Kei does for a new installation.
cat > bin/kei-proxy <<'STUB'
#!/bin/bash
echo "$*" >> "$LOG/kei.calls"; env > "$LOG/kei.env"
# On Linux: every other process here, as ps and /proc show it.
for p in /proc/[0-9]*; do
  [[ "$p" == "/proc/$$" ]] || tr '\0' '\n' < "$p/environ" >> "$LOG/others.env"
done 2>/dev/null || true
[[ "$KEI_RUNTIME_TOKEN" == secret-credential && ! -f "$LOG/kei.down" ]] || exit 1
case "$*" in
"runtime bootstrap") : > "$LOG/kei.active" ;;
"model profile --metadata-only") [[ -f "$LOG/kei.active" ]] && cat "$LOG/profile.json" ;;
serve) env > "$LOG/kei.serve"; echo served > "$KEI_RUNTIME_STATE_DIR/runtime.sock" ;;
*) exit 2 ;;
esac
STUB
export KEI_STATE="$tmp/state"
# asked lists what the app's start asked Kei; the guard runs beside it.
asked() { for _ in $(seq 40); do ! grep -q serve kei.calls || break; sleep 0.05; done; grep -v '^serve$' kei.calls || true; }
chmod +x candy-auctioneer bin/*
start() { ./scripts/container-start.sh "$@" >output 2>&1; }

# No model, no speech, no Kei: still an auction.
start; has '-published 127.0.0.1:8080' app.args; has 'No model' output; has 'No speech server' output
hasnt '-pi' app.args; hasnt '-stt-url' app.args; hasnt '-new' app.args
# A model by address, speech on the Mac.
MODEL_URL=http://host.containers.internal:8081/v1 MODEL_NAME=m SPEECH_URL=http://host.containers.internal:9931 CONTAINER_HOST=host.containers.internal NEW=1 start
has '-new -model-url http://host.containers.internal:8081/v1 -pi -model m -stt-url http://host.containers.internal:9931 -container-host host.containers.internal' app.args
# Kei gives the model, and the credential goes no further than kei-proxy.
echo secret-credential > kei.credential
echo '{"endpoint":"https://models.example/v1/","default_model":"some/model","auth_type":"none"}' > profile.json
start; has '-model-url https://models.example/v1 -pi -model some/model' app.args
[[ "$(asked)" == $'model profile --metadata-only\nruntime bootstrap\nmodel profile --metadata-only' ]] || fail "Kei calls: $(<kei.calls)"
# kei-proxy stays to check Pi's tools, on a private socket the app is told about.
has KEI_RUNTIME_SOCKET_PATH="$KEI_STATE/runtime.sock" app.env; for _ in $(seq 40); do [[ ! -s "$KEI_STATE/runtime.sock" ]] || break; sleep 0.05; done
[[ -s "$KEI_STATE/runtime.sock" ]] || fail "nothing guards the tools"
has KEI_RUNTIME_TOKEN=secret-credential kei.serve; has KEI_PROXY_LISTEN_ADDR=127.0.0.1:0 kei.serve
hasnt secret-credential app.env; hasnt secret-credential app.args; hasnt secret-credential output
# Only kei-proxy itself has the credential in its environment, and nobody in the arguments.
has KEI_RUNTIME_TOKEN=secret-credential kei.env; hasnt secret-credential timeout.seen; hasnt secret-credential kei.calls
[[ ! -e others.env ]] || hasnt secret-credential others.env
/bin/rm kei.calls; start; [[ "$(asked)" == 'model profile --metadata-only' ]] || fail "registered again"
# MODEL_URL wins: Kei is not asked for a model, but still guards the tools.
/bin/rm kei.calls; MODEL_URL=http://x/v1 start; has '-model-url http://x/v1' app.args; [[ -z "$(asked)" ]] || fail "asked Kei"; has serve kei.calls
/bin/rm kei.calls; KEI_TOOLS=off SHOW=off start; hasnt KEI_RUNTIME_SOCKET_PATH app.env; hasnt serve kei.calls; has '-pi -show=false' app.args
# A profile that needs a key, or makes no sense, or Kei down: no model, same auction.
for profile in '{"endpoint":"https://m.example/v1","default_model":"m","auth_type":"api_key"}' '{"endpoint":"file:///etc","default_model":"m","auth_type":"none"}' \
  '{"endpoint":"https://u:p@m.example/v1","default_model":"m","auth_type":"none"}' '{"endpoint":"https://m.example/v1","default_model":"-new","auth_type":"none"}' 'oops'; do
  echo "$profile" > profile.json; /bin/rm app.args
  start; hasnt '-model-url' app.args; has 'cannot be used' output; hasnt u:p@ output
done
: > kei.down; /bin/rm app.args; start; hasnt '-model-url' app.args; has 'Kei gave no model profile' output
# Your own lists win over the samples.
mkdir data; echo x > data/party-players.csv; start; has '-players data/party-players.csv -prizes prizes.csv' app.args

# The launcher.
cat > bin/podman <<'STUB'
#!/bin/bash
# Containers are files: name.<name> holds the id. As with podman, a name is taken
# once, and --cidfile is written only for a container that was made.
echo "$*" >> "$LOG/podman.calls"
case "$1" in
--version) echo podman 5 ;;
container) [[ ! -f "$LOG/hidden" && -f "$LOG/name.$3" ]] ;;
run)
  echo "$*" > "$LOG/run.args"
  while [[ "$1" != "" ]]; do case "$1" in --name) name=$2 ;; --cidfile) cid=$2 ;; esac; shift; done
  [[ ! -f "$LOG/name.$name" ]] || exit 125
  [[ -z "${cid:-}" ]] || echo "id-$$" > "$cid"
  ;;
stop) for f in "$LOG"/name.*; do [[ "$f" != "$LOG/name.${!#}" && "$(<"$f")" != "${!#}" ]] || /bin/rm "$f"; done ;;
esac
STUB
for tool in curl lsof caffeinate; do printf '#!/bin/bash\nexit 1\n' > "bin/$tool"; done
printf '#!/bin/bash\necho 192.168.50.14\n' > bin/ipconfig
printf '#!/bin/bash\necho "  interface: en0"\n' > bin/route
chmod +x bin/*
up() { ./scripts/up.sh >output 2>&1 || fail "up.sh"; }
up; has '-p 127.0.0.1:8080:8080 ' run.args; has '--read-only' run.args; has '--cap-drop ALL' run.args; has '--log-driver none' run.args
hasnt MODEL_URL= run.args; hasnt kei.credential run.args; hasnt SPEECH_URL run.args
PHONE=1 PORT=8090 NEW=1 up; has '-p 8090:8080' run.args; has 'PUBLISHED=127.0.0.1:8090,192.168.50.14:8090' run.args; has 'NEW=1' run.args
# Only a clear yes opens the network, and an unclear word starts nothing.
for word in 1 on yes true; do PHONE=$word up; has '-p 8080:8080' run.args; done
for word in "" off 0 no false; do PHONE=$word up; has '-p 127.0.0.1:8080:8080 ' run.args; hasnt 192.168.50.14 run.args; done
/bin/rm run.args
for word in maybe OFF 2 " "; do
  if PHONE=$word ./scripts/up.sh >output 2>&1; then fail "took PHONE=$word"; fi
  has 'is not clear' output; [[ ! -e run.args ]] || fail "started with PHONE=$word"
done
MODEL_URL=http://localhost:8081/v1 MODEL_NAME=q up; has 'MODEL_URL=http://host.containers.internal:8081/v1' run.args; has 'MODEL_NAME=q' run.args
MODEL_URL=https://models.example/v1 up; has 'MODEL_URL=https://models.example/v1' run.args
mkdir -p home/.candy-auctioneer; echo secret-credential > home/.candy-auctioneer/kei.credential
up; has "$HOME/.candy-auctioneer/kei.credential:/app/kei.credential:ro" run.args; hasnt secret-credential run.args; hasnt secret-credential output
KEI_CREDENTIAL=none up; hasnt kei.credential run.args
MODEL_URL=https://models.example/v1 up; hasnt kei.credential run.args
MODEL_URL=https://models.example/v1 KEI_CREDENTIAL="$HOME/.candy-auctioneer/kei.credential" up; has /app/kei.credential:ro run.args
# A second launch fails and leaves the auction that is running alone, also when both
# start at the same moment and only podman notices the name.
echo id-first > name.candy-auctioneer
for race in '' hidden; do
  [[ -z "$race" ]] || : > "$race"
  /bin/rm -f podman.calls
  if PORT=8090 ./scripts/up.sh >output 2>&1; then fail "a second auction with the same name started"; fi
  [[ "$(cat name.candy-auctioneer 2>/dev/null)" == id-first ]] || fail "the second launch stopped the first auction"
  hasnt 'stop ' podman.calls
done
/bin/rm hidden name.candy-auctioneer
up; has 'stop -t 5 id-' podman.calls
printf '#!/bin/bash\nexit 0\n' > bin/lsof
if ./scripts/up.sh >output 2>&1; then fail "took a busy port"; fi
has 'in use' output
echo "Container checks passed"
