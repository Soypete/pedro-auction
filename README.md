# Candy Auctioneer

A party game for a Mac, a TV and a phone. 29 players each get $100 of pretend money and bid on 29 candy prizes. The TV shows the item, the bids and the clock, and the host runs it from a phone. With a speech model, PedroBot calls the auction aloud and can hear bids like "Nora, forty five". With a language model, Pedro becomes the auctioneer: he opens and introduces the items, reacts to bids and announces steals and payouts. The app keeps the bids, the clock and the money, and the host can stop him at any time.

[![Watch the demo: Pedro runs a candy auction](https://img.youtube.com/vi/DlgX2wRVoYE/maxresdefault.jpg)](https://youtu.be/DlgX2wRVoYE)

[Watch the 4-minute demo](https://youtu.be/DlgX2wRVoYE): Kei setup, four computer voices bidding, and Kei refusing a transfer.

![The TV page: Otto leads at $45 for the Licorice Rope](docs/images/tv.png)

The players here are invented. [Use your own](#make-it-yours).

## Quick start: no model

You need git and [podman](https://podman.io) or Docker, running. No account and no model.

```sh
git clone https://github.com/Soypete/pedro-auction.git
cd pedro-auction
make up
```

The first build took under three minutes here. It prints two links for this Mac: the TV page, for a big screen connected to it, and the host page. The auction is saved in `data/`; `Ctrl+C` stops it and `make up` goes on where it was. `make up NEW=1` starts over and keeps the old one.

To run it from a phone on the same Wi-Fi:

```sh
make up PHONE=1
```

This opens the port on every network the Mac is on. Without `PHONE`, or with `PHONE=off`, it stays closed. Scan the QR code, and read [Data privacy](#data-privacy) first. There is a short [host card](docs/host-card.md).

Once the image is built, this needs no internet.

<img src="docs/images/phone.png" width="260" alt="The host's phone, with a button for each player">

## Add the voice

One 1.4 GB model, LFM3-Audio-2B, hears the bids and speaks. It runs on the Mac itself, not in the container, because containers on a Mac cannot use its GPU.

```sh
brew install llama.cpp
make speech-model
make up
```

`make speech-model` downloads the model and checks it. `make up` then starts the speech server and stops it at the end. Then turn the microphone on with the button on the TV page, on the Mac. The Mac does the listening, not the phone.

For the auctioneer's calls, make the clips once. This needs [Go](https://go.dev/dl/) 1.27 and plays nothing:

```sh
make voices
```

It makes 285 clips, which took 10 minutes here. You can stop it and go on later.

## Add Qwen: Pedro runs the auction

Qwen finds Pedro's words, and picks a tool when you ask him for something. Any OpenAI-compatible server with tool calls should do; this was tested with Qwen 3.8 27B.

| | |
|---|---|
| Download | 17.7 GB, `Qwen3.8-27B-UD-Q4_K_XL.gguf` |
| Memory | 32 GB or more if it runs on this Mac |

**On this Mac.** *Not tried: our tests used Qwen on another machine.*

```sh
llama serve -hf unsloth/Qwen3.8-27B-GGUF -hff Qwen3.8-27B-UD-Q4_K_XL.gguf --no-mmproj \
  --alias qwen3.8-27b --jinja -c 16384 --host 127.0.0.1 --port 8081
```

`make up` finds a server on port 8081 by itself.

**On another machine,** give its address:

```sh
make up MODEL_URL=http://YOUR-SERVER:8081/v1 MODEL_NAME=qwen3.8-27b
```

**From a Kei model profile.** With [Kei](https://docs.haikeilabs.com/quickstart/pi), the address and model name can come from a [model profile](https://docs.haikeilabs.com/kei/runtime/model-profiles) with auth type `none`. Save the runtime credential in `~/.candy-auctioneer/kei.credential` (or set `KEI_CREDENTIAL`) and run `make up`. `MODEL_URL` wins over Kei. The file is mounted read-only; it is not in the image, the container's settings or the logs. `kei-proxy` 0.22.2 takes the credential only from its environment, so it is in the environment of that program and of no other: for a moment at start, and then as long as the auction runs, because `kei-proxy serve` stays to check Pi's tools. The mounted file stays readable to the programs in the container while it runs. To manage profiles, [install the kei CLI](https://docs.haikeilabs.com/kei/get-started/install-the-cli).

With a credential, Kei also checks every tool call of Pi's before it runs. See [Kei and Pi's tools](#kei-and-pis-tools).

Without a model, you run the auction with the buttons or your voice, and there are no jokes.

## How Pedro runs the auction

You open the first item. From then on Pedro does: he opens and introduces each item, reacts to bids now and then, wakes up a quiet room, cheers the winners, and puts payouts on your phone.

- **To take over,** tap **Stop Pedro** or say "Pedro, stop" with the microphone on. He falls silent and the clock pauses. The microphone is closed while he speaks, so say it in a gap, or tap. **Let Pedro run**, or "Pedro, go on", hands it back. **Pause** stops the clock as before.
- **Money and prizes wait for your Yes,** as before: payouts, gifts, steals, chip-ins and selling early. Going on after a payout waits too, also when you ask Pedro for it, because only you can see that the change is out.
- **A late action is refused.** What you ask Pedro counts for the auction as it was then; spoken words, as it was when you began to speak. If the item is over, or the clock was paused or something undone meanwhile, he does nothing and tells you to ask again.
- **The app checks every sentence before it is spoken.** A name, price or item number that does not fit the moment, a price that nobody has bid yet, a "sold" or "going once" of his own, a hint at a surprise, or an unkind word: the line is dropped. The check is made of word lists, so it stops good lines too, and an odd one can still get through.
- **The app never waits for him.** Pi is asked for the next item while the TV still celebrates, so that his words are ready. When an item is due and Pi has not opened it after 2.3 seconds, the app does, with its own introduction. The same goes when Pi or the model is down. Names and prices are called from the app's own clips.
- **Bidders come first.** While Pedro speaks the microphone is closed, so that he cannot bid. During bidding he says a short line at most every six seconds, and none near the end.
- `make up SHOW=off` keeps the auction in your hands. Pedro then only answers.

`data/decisions.jsonl` lists what Pedro wanted to say or do, and who allowed or stopped it: `tail -20 data/decisions.jsonl`.

## Pi and the sandbox

Pedro is [Pi](https://www.npmjs.com/package/@earendil-works/pi-coding-agent), pinned, inside the same container. There is nothing more to connect: with a model, `make up` starts it. Pedro also takes requests: tap **Ask Pedro** on the host page and speak to the Mac, or type. For example: "Nora forty five" or "who won item four?" With the microphone on, saying "Pedro" works too.

Pi has only the auction's tools: no shell, files or web. The app checks every action by what it would do: if any balance, the pot, a prize or an unpaid sale would change, it waits for the host's **Yes**. That includes undoing a sale. Undoing a bid does not wait.

`make pi` opens Pi in a terminal, for an auction from `make practice` or `make party`. There it can only look: the app refuses its actions. To ask for an action, use Ask Pedro on the host page. This guards against a model's mistakes, not against other programs on your Mac, which can act as the host.

### Kei and Pi's tools

With a Kei credential, `make up` keeps `kei-proxy` running in the container, and the app asks it about every tool call of Pi's. The tools are called `auction.start`, `auction.bid` and so on. Only one clear yes ("permit", or "allow") for that tool lets a call run. A no, an unclear answer or no answer stops it and goes into `data/decisions.jsonl`. The auction goes on, and your own buttons never ask Kei. When Kei stops something you asked Pedro for, the phone tells you to use the button. The app's own rules still apply after Kei's.

**Until Kei knows these tools and a policy allows them, it denies them all.** We tried all 21 tools in the container with `kei-proxy` 0.22.2 and a real policy: it allowed the everyday ones and `payout`, which still waits for your Yes, and denied `transfer`, `settle`, `gift`, `steal`, `sold` and `continue`. Those you do with the buttons.

```sh
make kei-tools   # writes data/kei-tools.json; needs Node
kei harness sync --harness custom --manifest data/kei-tools.json
```

Then allow the tools [with a policy](https://docs.haikeilabs.com/kei/reference/policy-targets) such as `tool:auction.start`. To use Kei for the model only, run `make up KEI_TOOLS=off`. With `MODEL_URL`, Kei takes part only if you also name the file in `KEI_CREDENTIAL`.

### What each way of running it protects

| | Files on the Mac | Network |
|---|---|---|
| `make up` (default) | Sees only `data/`, `cache/voice` and the Kei credential, if used. Not root, read-only system | **Not limited.** A program in the container can reach the internet |
| `make practice`, `make party` (no container) | **Not isolated.** Pi is an ordinary program on your Mac; only its tool list limits it | Not limited |
| OpenShell sandbox | Planned | Planned |

We tried this image in [OpenShell](https://docs.haikeilabs.com/quickstart/pi), which can limit the network to named servers. It did not start, so it is not included. For Pi in a sandbox, follow that quickstart.

To run without a container you need Go, Node 22 and `make pi-install`. `make practice` is for trying things and `make party` for the real one. **Both open the port to your network,** for the phone. `make party PHONE=off` keeps it closed.

## Architecture

```mermaid
flowchart LR
  TV["TV page on the Mac<br/>(microphone)"]
  Phone["Host page<br/>phone or Mac"]
  subgraph Mac["Your Mac"]
    Speech["Speech server<br/>LFM3-Audio-2B, llama.cpp"]
    Data[("data/<br/>auction log, host key")]
    subgraph Box["Container"]
      App["Auction app<br/>rules, money, pages"]
      Pi["Pi<br/>auction tools only"]
      KP["kei-proxy<br/>checks tools"]
    end
  end
  Model["Qwen server<br/>this Mac or another machine"]
  Kei["Kei<br/>model profile, policies"]
  App <-->|"live view, short clips"| TV
  Phone <-->|host key| App
  App <-->|"clips and text"| Speech
  App --- Data
  App -->|"moments, Ask Pedro"| Pi
  Pi -->|"words and tools; money waits for Yes"| App
  App <-->|"may Pi do this?"| KP
  Pi <--> Model
  App <-->|jokes| Model
  KP <-->|"model address, policies"| Kei
```

**Fast lane:** a name and a price become a bid in plain code, with no language model.
**Slow lane:** the app tells Pi what just happened or what the host asked. Pi and Qwen answer with words, one of the auction's tools, or both, and the app checks them.

## Data privacy

**Tell people when the microphone is on, above all children and their parents.** The game is made for a room with names, voices and money in it, even if the money is pretend.

- **Microphone.** The TV page on the Mac sends short clips to the app, which passes them to the speech server. The app accepts only a speech server on this Mac, or the container's own name for this Mac when `make up` sets it. The app keeps clips in memory and does not save them. The speech server is a separate program: `make up` starts llama.cpp's with its output going to `data/speech-server.log`, but if one is already running on that port the app uses it, and what that one keeps is up to it.
- **What is saved.** The app saves these in `data/`, and they stay until you delete it:
  - `party.jsonl` and the `party-*.csv` reports: names and how they sound, prizes, bids, winners and balances. Old auctions are kept as backups.
  - `mic.log`: for each clip, the time, length, how long it took, and the players heard. No audio and no other words.
  - `pi.log`: each tool Pi used, with players and amounts. `decisions.jsonl`: what Pedro said, what was stopped and by whom, but not the words of a stopped line. Anything that is not a real player or tool is written as "unknown".
  - `host.key`: the key in the phone link. `speech-server.log`: what the speech server prints.
- **`cache/voice`** is separate from `data/`. It holds only made voices: the auctioneer's clips, with names, and Pedro's own lines, answers and jokes.
- **What the model gets.** When Pedro runs the auction: the item's public name and clue, and the leader or winner with the price. Jokes: the public name, clue and state of the item, never a wrapped surprise or a player. Ask Pedro, by button, typing or by calling "Pedro" with the microphone on, and `make pi`: your words as text, the player names and how they sound, the current item and bid, and past winners and prices. Balances go only if Pi opens the people report, which it is told to do only for a question about someone's cash; that report has everyone's. A refusal that names one player's balance, such as a bid above it, can go too. No audio.
- **If the model is on another machine,** all of that text goes there, and over plain HTTP anyone on the way can read it. With the model on this Mac, or no model, it stays here.
- **Kei,** only if you give a credential: `kei-proxy` signs in to Kei with it at start, registers this installation the first time, reads the profile, and then gets the name of each tool Pi wants to use, without the player or the amount. `kei-proxy` reports these decisions to Kei. The app gives it no names, bids or audio.
- **The links** that `make up` prints for the phone, the host page and the TV hold a key. The phone's is plain HTTP on your network. **Anyone with one of these links controls the auction.** A browser stays signed in for 7 days. Watching the TV page needs no key, so with `PHONE=1` anyone on the network can watch it.
- **The container** keeps Pi and the app away from the rest of your files. It does not limit the network, and it does not protect `data/`, which it needs.
- **Downloads.** The first build and `make speech-model` fetch files from Docker Hub, Debian, npm, Haikei and Hugging Face.

To forget a party, delete `data/` and `cache/`.

## Known limits

- **Loud rooms.** In our tests with computer voices, one clear name at a time was heard right in 145 of 174 clips, and none was taken for someone else. In made-up room noise it was 40 of 72, and when two spoke at once it never got both. **Use the phone's Names buttons in a loud room.** [How this was measured](#how-the-figures-were-measured).
- **Pedro needs a model server that isn't busy with other work.** On a slow one the app does most of the talking, and Ask Pedro gives up after 12 seconds and says so. The server in our tests was shared, and on a busier stretch of it the app opened 16 of 31 items.
- **Exactly 29 players and 29 prizes.** The money rules are built on that.
- **Names** are one word of 2 to 12 letters. If a name could be two players, it is a tie and the host picks; the app does not guess.
- After a Mac has slept, podman's clock can be wrong for a while.

### How the figures were measured

Each is one run on one Mac, in December 2026. Yours will differ a little: the voices come from your macOS and the speech model does not always answer the same. First run `make mic-clips`, and keep `make speech` running in another window. The four rows about whole auctions were measured at commit `715843b`, and the first about Ask Pedro at `7aa8cbe`. "Opened" is when bidding starts; "first word" is when the clip was sent to the TV, and it needs the speech server.

| Figure | How | Repeat it with |
|---|---|---|
| 145 of 174 right, 0 wrong | Four macOS voices say each of the 29 names, two of them also in a phrase. The recordings go through the microphone code and the speech model | `go run ./evals/mic` |
| 40 of 72 right, 0 wrong | Two names per voice in nine kinds of made-up noise | `go run ./evals/mic -room` |
| Both names in 0 of 10 | Two voices mixed at equal loudness | `go run ./evals/mic -multi` (also needs FFmpeg) |
| 44 of 44 typed requests right | Which tool Pi picks for a typed sentence, with Qwen 3.8 27B, on throwaway auctions. Measured before Pi in a terminal became look-only; not run again since | `make pi-evals`, with `MODEL_URL` and `MODEL_NAME` |
| Pi opened 27 of 31 items, the app the other 4. No wait over 3 seconds | A whole auction with Qwen 3.8 27B on a shared server that answered a tiny question in under a second: 28 items after the host's first, and 3 steal rounds. Pi is killed once and the model slowed down for three items on purpose | `SPEECH_URL=http://127.0.0.1:9931 make show-eval ARGS=-real`, with `MODEL_URL` and `MODEL_NAME` |
| Pedro's first line sent to the TV 0.08 s after an item was due, 1.8 s at worst; 1.7 s after a sale, 2.2 s at worst | The same auction, half of the times below the first figure. After a sale the app's own call plays meanwhile. | The same |
| 67 of his lines sent to the TV, 16 rejected by the line checks | The same auction | The same |
| 28 of 31, first line sent to the TV after 0.08 s | The same auction with a stand-in for the model | `SPEECH_URL=http://127.0.0.1:9931 make show-eval`. Without the speech server it reports no first word |
| 37 of 38 requests to Ask Pedro right without thinking, 3.1 s to the action. The wrong one: a bare "forty five" set the asked price instead of asking who bids | Qwen 3.8 27B, one request at a time | `node evals/pi/pedro.mjs -at-once=1 -thinking=off`, with `MODEL_URL` and `MODEL_NAME` |
| With low thinking 34 of 38 right and 4 too late, 4.4 s, so thinking is off | The same requests at the earlier commit `231c869`; not run again since | `node evals/pi/pedro.mjs -at-once=1 -thinking=low`, with the same two |
| About 600 clips, no voice bid accepted | The log of the one real, loud party, where the one item opened went unsold after 30 seconds | **Cannot be repeated:** that log is private |

Times for builds, downloads and voice clips are from one Mac too.

## Make it yours

- **Players:** copy `players.csv` to `data/party-players.csv` and edit it. `sounds_like` holds other spellings the speech model may write, separated by spaces. It is optional. A name the auction already uses as another word is refused at the start. `data/` is not in git, so real names stay out of it.
- **Prizes:** copy `prizes.csv` to `data/party-prizes.csv`.
- Then run `make voices` again for the new names, and `make up NEW=1`.
- **Artwork:** swap in your own if you want to change it or use it commercially. The files are listed in [LICENSE-ART.md](LICENSE-ART.md).

`make help` lists the commands and `make test` runs the tests, which need Go, Node and no model. `make mic-clips` records computer voices to files for the microphone tests, without playing them.

## Licence

- **Code:** [MIT](LICENSE).
- **Soypete Tech artwork:** Creative Commons, see [LICENSE-ART.md](LICENSE-ART.md).
- **Fonts:** their own licences, next to them in `web/static/brand/fonts`.
- **Models** are not included; you download them. LFM3-Audio-2B has the [LFM Open License 1.0](https://huggingface.co/LiquidAI/LFM3-Audio-2B-GGUF/blob/main/LICENSE), which limits commercial use to organisations under $10 million a year in revenue. Qwen 3.8 27B is [Apache 2.0](https://huggingface.co/Qwen/Qwen3.8-27B/blob/main/LICENSE).
