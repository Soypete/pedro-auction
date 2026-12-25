# Microphone replay

Run `make mic-clips` once: it records computer voices straight to files, for the
names in players.csv, and plays nothing. Then, from the repository root, with
Node, Go and the local speech service already running on port 9931, run
`go run ./evals/mic`. Use `-dev` to exclude Karen
and Junior and inspect misses on Daniel and Samantha. Keep both holdout
voices out of tuning. The runner never starts or stops the speech service.

The 174 computer-voice WAVs include all 29 names for each voice.
Daniel also says the name with a price, and Samantha introduces it with
“It's”. The detector runs the production AudioWorklet in 128-sample blocks
at five speech levels with seeded background noise. Each detection count
is the number of recordings yielding at least one clip. A split means the
detector emitted more than one clip for that call.

To keep runtime short, only the −30 dB clips go through the production WAV
encoder, transcription client and name matcher. A call counts as right if
the expected player is among the suggestions, wrong if only other players
are suggested, and missed if no one is suggested. Each fixture counts once.
The separate chatter check passes 50 text phrases directly to the matcher.
These recordings do not measure microphone placement, room acoustics or
speech recognition on real party chatter.

Run `node --test scripts/mic_test.js` to check the TV state, playback gate
and detector without a model or microphone.

## Noisy rooms

Run `go run ./evals/mic -room`. It sends the clips that the detector cuts out of
noisy recordings to the same local speech service. Use `-room -dev` for only
Daniel and Samantha. Karen and Junior remain separate holdouts.

Each of nine conditions has two bare names per voice. Speech is scaled to
−30 dBFS active RMS and mixed at 9, 15 or 21 dB signal-to-noise ratio with
steady seeded noise, a mix of 12 overlapping computer voices and noise, or
steady noise whose gain rises 9 dB over 320 ms after the name. Each trial
includes 700 ms of room sound before the recording and three seconds after.

Delay is measured from the end of the clean name (trailing 20 ms windows
below 2.5% of active RMS removed) to the first worklet send. It excludes
transcription. The median counts calls with a clip overlapping the name.
A missing clip is a miss, never a zero delay. The cap fraction counts
overlapping clips reaching 150 frames before tail trimming. Two or more
overlapping clips from a single call count as a split. These controlled mixtures cannot
reproduce the exact acoustics or gain control of a live room.

## Shouts over conversation and overlapping calls

Run `go run ./evals/mic -multi` from the repository root with FFmpeg, Node,
Go and the local transcription service available. Add `-dev` to see misses.
The command mixes the synthetic WAVs in memory and never opens a
microphone or speaker. No new speech is generated.

Each of ten Samantha/Daniel pairs is replayed simultaneously at equal gain,
with the second voice reduced by 10 dB, and with the second voice delayed by
300 or 900 ms. For the shout trials, two conversational recordings play
together in the mix at −15 or −8 dB gain and the first name starts at 1.5 s.
These are mixer gains, not measured acoustic signal-to-noise ratios. The
limiter, 16 kHz samples and −30 dBFS active level follow the original test.
The low background noise uses a fixed seed for repeatable comparisons.

A separate 60-second negative control places level-matched names inside
sentences in both conversations. Every clip goes through the production
encoder, local transcription and whole-phrase name matcher. Any unexpected
name, even alongside a correct one, fails the run. Zero clips in the
negative control is a pass. All and partial count distinct expected names
across clips in a trial. They measure recognition, not the number of bids.
A single clip with multiple names remains a phone choice. Separate clear
calls can place successive bids. Playback gating, transcription latency and
real room acoustics can affect which calls reach a live auction.
