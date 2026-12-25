# The whole auction in one image: the app with its pages, Pi with only the
# auction's tools, and kei-proxy, which can look up a Kei model profile.
# No models, no recordings and no secrets are in it. `make up` builds and runs it.

ARG GO_IMAGE=docker.io/library/golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e
ARG NODE_IMAGE=docker.io/library/node:22-bookworm-slim@sha256:c88745c2d38bc82ba20d2bdfdb18423b1d2b8968dbcfc6dbae140044ed14b31e

FROM ${GO_IMAGE} AS app
WORKDIR /src
COPY go.mod *.go ./
COPY internal ./internal
COPY web ./web
RUN CGO_ENABLED=0 go build -trimpath -ldflags=-s -o /out/candy-auctioneer .

# Kei's public installer checks its download against the published checksums. The
# program must also match the sums written here.
FROM ${GO_IMAGE} AS kei
ARG KEI_PROXY_VERSION=0.22.2
RUN set -eu; \
    curl -fsSL https://haikeilabs.com/install.sh | sh -s -- --proxy-only -v "$KEI_PROXY_VERSION" -d /out; \
    case "$(uname -m)" in \
      aarch64) sum=6064ba505ae48054930aa48cacda37632b9e343de1b9dc1c8ecf95f2a6278636 ;; \
      x86_64) sum=b3cfea75aee1eea144ea0266374ebb149c7d66ea46b1cc8183756d01e46fda1d ;; \
    esac; \
    echo "$sum  /out/kei-proxy" | sha256sum -c -

FROM ${NODE_IMAGE} AS pi
WORKDIR /pi
COPY pi/package.json pi/package-lock.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund

FROM ${NODE_IMAGE}
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates \
 && rm -rf /var/lib/apt/lists/* /usr/local/lib/node_modules /opt/yarn-* \
      /usr/local/bin/npm /usr/local/bin/npx /usr/local/bin/corepack /usr/local/bin/yarn /usr/local/bin/yarnpkg
COPY --from=kei /out/kei-proxy /usr/local/bin/kei-proxy
WORKDIR /app
COPY --from=pi /pi/node_modules ./pi/node_modules
COPY pi/*.ts pi/*.md pi/tools.json pi/package.json ./pi/
COPY scripts/pi.sh scripts/container-start.sh ./scripts/
COPY players.csv prizes.csv ./
COPY --from=app /out/candy-auctioneer ./
RUN mkdir -p data cache/voice && chown 1000:1000 data cache/voice
USER 1000:1000
ENV HOME=/tmp AUCTION_PI_HOME=/tmp/pi
EXPOSE 8080
ENTRYPOINT ["/app/scripts/container-start.sh"]
