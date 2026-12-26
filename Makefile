.PHONY: help
help: ## List the commands
	@awk -F ':.*## ' '/^[a-z0-9-]+:.*## /{printf "  make %-16s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

# --- In a container. Settings: PHONE=1 NEW=1 PORT= MODEL_URL= MODEL_NAME= KEI_CREDENTIAL= SHOW=off
.PHONY: up
up: ## Run the auction in a container (podman or docker)
	@./scripts/up.sh

.PHONY: kei-tools
kei-tools: ## Write Pedro's tools as a list Kei can register: data/kei-tools.json
	@mkdir -p data && node scripts/kei-tools.mjs > data/kei-tools.json && echo "data/kei-tools.json"

# --- The voice, on this Mac.
.PHONY: speech-model speech voices
speech-model: ## Download the speech model (1.4 GB)
	@./scripts/speech.sh install
speech: ## Run the speech server until Ctrl+C (up, party and practice start it too)
	@./scripts/speech.sh serve
own = $(firstword $(wildcard data/party-$(1).csv) $(1).csv)
voices: ## Make the auctioneer's voice clips; plays nothing
	go run ./cmd/voices -prizes $(call own,prizes) -players $(call own,players)

# --- Directly on this Mac, without a container.
.PHONY: build practice practice-resume party party-new pi-install pi
build:
	go build -o candy-auctioneer .
practice: build ## Run a new practice auction directly on this Mac
practice-resume: build ## Go on with the practice auction
party: build ## Run or resume the real auction directly on this Mac
party-new: build ## Start the real auction over; the old one is kept
practice practice-resume party party-new:
	@./scripts/party.sh $@
pi-install: ## Install the pinned Pi for running directly on this Mac
	cd pi && npm ci --omit=dev --ignore-scripts --no-audit --no-fund
pi: ## Ask Pi about an auction from make practice or make party; it can only look
	@./scripts/pi.sh

# --- Tests. None of them plays a sound.
.PHONY: test e2e show-eval pi-evals pedro-evals mic-clips
test: ## Unit and script tests; no model needed
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	go vet ./...
	go test -race ./...
	./scripts/party_test.sh
	./scripts/container_test.sh
	node --test pi/pi.test.mjs scripts/mic_test.js web/playback.test.cjs
mic-clips: ## Record computer voices to files, for e2e and evals/mic
	@./scripts/mic-clips.sh
e2e: ## Whole parties in a muted Chrome; needs the speech server and a model
	@node evals/e2e/run.mjs
pi-evals: ## Typed requests to Pi, scored; needs a model
	node evals/pi/run.mjs
show-eval: ## A whole auction run by Pedro, about 8 minutes; -real needs a model
	node evals/pi/show.mjs $(ARGS)
pedro-evals: ## Ask Pedro, a full auction and spoken requests; needs a model and speech
	node evals/pi/pedro.mjs
	node evals/pi/fullrun.mjs
	node evals/pi/spoken.mjs
