FROM golang:1.26.8-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd/dock-init ./cmd/dock-init
COPY cmd/dock-sshd ./cmd/dock-sshd
RUN CGO_ENABLED=0 go build -trimpath -o /out/dock-init ./cmd/dock-init && CGO_ENABLED=0 go build -trimpath -o /out/dock-sshd ./cmd/dock-sshd

FROM node:24.24.0-bookworm-slim AS base
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git openssh-client rsync ripgrep python3 python3-venv make g++ bash curl wget unzip tmux tini libnss-wrapper && rm -rf /var/lib/apt/lists/*
COPY --from=builder /out/ /usr/local/bin/
COPY image/workspace-shell image/workspace-apt image/workspace-supervise /usr/local/bin/
RUN chmod 0755 /usr/local/bin/workspace-shell /usr/local/bin/workspace-apt /usr/local/bin/workspace-supervise
# Seed pip once in the image at its final absolute prefix.
RUN python3 -m venv /workspace/.venv && tar -C /workspace -cf /opt/venv.tar .venv && rm -rf /workspace/.venv
WORKDIR /workspace
ENTRYPOINT ["/usr/bin/tini","--","/usr/local/bin/dock-init"]

FROM base AS browser
ENV PLAYWRIGHT_BROWSERS_PATH=/opt/playwright
RUN npm install -g playwright@1.65.2 && playwright install --with-deps chromium
COPY image/workspace-browser /usr/local/bin/
RUN chmod 0755 /usr/local/bin/workspace-browser
