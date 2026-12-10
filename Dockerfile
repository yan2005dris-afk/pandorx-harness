# Multi-stage Dockerfile for clean install verification (Issue #147, S1 & S3)
# Stage 1: Build binary from clean checkout
FROM golang:1.27 AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o /out/pandorx ./cmd/pandorx

# Stage 2: Clean environment without any external coding-agent CLIs
FROM debian:bookworm-slim AS no-agents

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    git \
    && rm -rf /var/lib/apt/lists/*

RUN useradd -m -s /bin/bash testuser

COPY --from=build /out/pandorx /usr/local/bin/pandorx

USER testuser
WORKDIR /home/testuser
ENV HOME=/home/testuser
ENV USER=testuser

CMD ["pandorx", "version"]

# Stage 3: Environment with pinned agent CLIs (claude and opencode)
FROM debian:bookworm-slim AS with-agents

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    git \
    nodejs \
    npm \
    && rm -rf /var/lib/apt/lists/*

# Install pinned versions of claude and opencode
RUN npm install -g @anthropic-ai/claude-code@2.1.318 opencode-ai@1.19.5

RUN useradd -m -s /bin/bash testuser

COPY --from=build /out/pandorx /usr/local/bin/pandorx

USER testuser
WORKDIR /home/testuser
ENV HOME=/home/testuser
ENV USER=testuser

CMD ["pandorx", "version"]
