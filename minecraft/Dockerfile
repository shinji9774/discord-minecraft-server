# 土台のタグと Minecraft の版は組で上げる。
# 新しい Minecraft が新しい Java を要求するときは、土台のタグも上げる。
# RUN は使わない（x86_64 のランナーでそのまま linux/arm64 向けに作るため）。
FROM itzg/minecraft-server:2026.11.1

ENV TYPE=VANILLA \
    VERSION=26.3 \
    STOP_SERVER_ANNOUNCE_DELAY=30 \
    STOP_DURATION=60 \
    SERVER_RUNNER=/usr/local/bin/mc-server-runner-skip-when-empty

COPY --chmod=0755 runner.sh /usr/local/bin/mc-server-runner-skip-when-empty
