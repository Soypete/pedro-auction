# Party test

`make e2e` plays whole parties through the real app and a muted Chrome. It
needs macOS, Go, Node 25, Chrome, the Samantha voice of `say`, and:

- `make mic-clips` and `make voices`, once
- `make pi-install`, once
- the speech server on port 9931 (`make speech`), or `STT_URL`
- a model at `MODEL_URL` (default `http://127.0.0.1:8081/v1`) for part D
- a private network address, for the phone link

Other settings: `CHROME_BIN`, `PI_BIN`, `VOICE_DIR`. For part of it, use
`node evals/e2e/run.mjs A C`.

Each scenario runs a separate binary with a disposable key, auction, CSVs
and log on an OS-assigned port. As with phone mode at a party, the TV page
is public on the LAN during the test. Chrome uses separate browser contexts
and a 390 × 844 phone. Only the microphone input is supplied by the test.
The TV's own audio feeds back into the stream alongside spoken fixtures.
Every test Chrome launches with `--mute-audio`. The harness checks the
running browser's flags before navigating. Keep speech fixtures file-only
with `say -o` and never play them through the Mac's speakers.
The bidder WAVs come from evals/mic. The test never opens a hardware mic.

- A uses real deadlines and checks that a bid begins before the final zero
  and commits after it. The two-name phrase needs both phone choices.
- B runs the two no-bid windows in real time. It replays every JSONL event
  and reconciles CSV rows with the live state received by both pages.
  Player balances are private, so the TV must omit them.
- C drops actual HTTP connections on a temporary listener, kills only the
  test app's Pi child, reloads the TV and disconnects the phone in Chrome. For
  a dead speech server it uploads fixed clips itself and bids while each one
  hangs; hearing speech in the browser is part A's job.

The table includes scenario totals. A failed prerequisite stops dependent
steps in that scenario. Independent scenarios keep running. Any failure
or timeout produces a nonzero exit.

D runs after A because both use the same speech recognizer. It uses the
real Pi model endpoint configured by scripts/pi.sh (`MODEL_URL`).
It sends test requests and auction state, including roster names, to that
endpoint. It checks that chatter stays private, a spoken sale waits for Yes, and
a fresh Pi session answers a wake-word question using the items report.
The two Pi processes have separate temporary homes and no saved sessions.

E lets Pedro run the auction, with a stand-in for the model: he opens an item,
the microphone does not hear him, a shouted name still bids, and "Pedro, stop"
gives the auction back to the host.

Timing matters: close other heavy programs and keep the Mac awake
(`caffeinate -dims make e2e`). The speech model does not hear every computer
voice every time, so run A again before looking for a fault in the app.
