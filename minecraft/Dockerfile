# ビルドコンテキストはリポジトリのルート: docker build -f minecraft/Dockerfile .
# worldkeeper は 1 段目で、ビルドを動かすホストのまま linux/$TARGETARCH 向けにクロスコンパイルする。
FROM --platform=$BUILDPLATFORM golang:1.27.4 AS worldkeeper-build
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -o /out/worldkeeper ./cmd/worldkeeper

# 土台のタグと Minecraft の版は組で上げる。
# 新しい Minecraft が新しい Java を要求するときは、土台のタグも上げる。
# 2 段目は RUN を使わない（x86_64 のランナーでそのまま linux/arm64 向けに作るため）。
FROM itzg/minecraft-server:2026.12.0

ENV TYPE=VANILLA \
    VERSION=26.4.1 \
    STOP_SERVER_ANNOUNCE_DELAY=30 \
    STOP_DURATION=60 \
    SERVER_RUNNER=/usr/local/bin/worldkeeper \
    ENABLE_WHITELIST=TRUE \
    ENFORCE_WHITELIST=TRUE \
    ENABLE_AUTOSTOP=TRUE \
    AUTOSTOP_TIMEOUT_EST=600 \
    AUTOSTOP_TIMEOUT_INIT=600 \
    TZ=Asia/Tokyo

COPY --from=worldkeeper-build /out/worldkeeper /usr/local/bin/worldkeeper
