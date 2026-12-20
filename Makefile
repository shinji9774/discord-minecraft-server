.DEFAULT_GOAL := help

MINECRAFT_IMAGE ?= discord-minecraft-server-minecraft:test

IMAGE ?= discord-minecraft-server:latest
REGISTER_IMAGE ?= discord-minecraft-server:register
IT_IMAGE ?= discord-minecraft-server:it

# bot トークンを持つ SSM パラメータ（SecureString）のリージョンと名前
AWS_REGION ?= ap-northeast-1
BOT_TOKEN_PARAMETER_NAME ?= /discord-minecraft-server/bot-token

# Go のバージョンの正は Dockerfile の build-base の golang タグ。golang イメージはそこから決める
DOCKERFILE ?= Dockerfile
DOCKERFILE_GO_IMAGE := $(shell awk '$$1 == "FROM" && $$NF == "build-base" { print $$2; exit }' $(DOCKERFILE))
GO_IMAGE ?= $(DOCKERFILE_GO_IMAGE)

# actionlint の版。上げるときはこの行を書き換える
ACTIONLINT_VERSION ?= v1.7.12

# cfn-lint は Python 製なので、uv のイメージの中で動かす。版は uv.lock で固定する
UV_IMAGE ?= ghcr.io/astral-sh/uv:0.10.2-python3.13-trixie-slim

# golang コンテナ内の作業ディレクトリとキャッシュ。キャッシュは名前付きボリュームで持ち回る
CONTAINER_WORKDIR := /src
CONTAINER_CACHE_DIR := /cache
GO_CACHE_VOLUME ?= discord-minecraft-server-go-cache
DOCKER_SOCKET := /var/run/docker.sock
# --network host のコンテナからは、兄弟コンテナの公開ポートに localhost で届く
TESTCONTAINERS_HOST := localhost
DOCKER_SOCKET_GID := $(shell stat -c %g $(DOCKER_SOCKET) 2>/dev/null)

# ホストの uid/gid で動かし、リポジトリに root 所有のファイルを残さない
DOCKER_GO_RUN = docker run --rm \
	--user $(shell id -u):$(shell id -g) \
	--group-add $(DOCKER_SOCKET_GID) \
	--network host \
	-v $(CURDIR):$(CONTAINER_WORKDIR) -w $(CONTAINER_WORKDIR) \
	-v $(GO_CACHE_VOLUME):$(CONTAINER_CACHE_DIR) \
	-v $(DOCKER_SOCKET):$(DOCKER_SOCKET) \
	-e HOME=$(CONTAINER_CACHE_DIR)/home \
	-e GOMODCACHE=$(CONTAINER_CACHE_DIR)/mod \
	-e GOCACHE=$(CONTAINER_CACHE_DIR)/build \
	-e IT_IMAGE=$(IT_IMAGE) \
	-e MINECRAFT_TEST_IMAGE=$(MINECRAFT_IMAGE) \
	-e TESTCONTAINERS_HOST_OVERRIDE=$(TESTCONTAINERS_HOST) \
	$(GO_IMAGE)

# go が実行できればホストで、できなければ golang コンテナで実行する
ifneq ($(shell go version >/dev/null 2>&1 && echo ok),ok)
GO_RUN = $(DOCKER_GO_RUN)
GO_RUN_DEPS = docker-cache-volume
endif

.PHONY: help minecraft-image minecraft-test vet test image-runtime image-register image-it image test-it it docker-cache-volume docker-remove-cache-volume register lint

help: ## ターゲットの一覧
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "\033[36m%-30s\033[0m: %s\n", $$1, $$2}' $(MAKEFILE_LIST)

minecraft-image: ## Minecraft サーバのイメージを作る
	docker build -f minecraft/Dockerfile --build-arg MINECRAFT_VERSION=$$(cat minecraft/minecraft-version) -t $(MINECRAFT_IMAGE) .

# イメージは事前に minecraft-image で作っておく
minecraft-test: $(GO_RUN_DEPS) ## Minecraft イメージの結合テスト（ワールドの退避と復元、無人の自動停止）
	MINECRAFT_TEST_IMAGE=$(MINECRAFT_IMAGE) $(GO_RUN) go test -v -tags integration -count=1 -timeout 30m ./test/minecraftit/...

vet: $(GO_RUN_DEPS) ## go vet を実行する
	$(GO_RUN) go vet ./...

test: $(GO_RUN_DEPS) ## go test を実行する
	$(GO_RUN) go test -v ./...

image-register: ## コマンド登録用のイメージを作る
	docker build --target register -t $(REGISTER_IMAGE) .

image-it: ## 結合テスト用のイメージを作る
	docker build --target it -t $(IT_IMAGE) .

image-runtime: ## 本番用のイメージを作る
	docker build --target runtime -t $(IMAGE) .

image: image-runtime image-register image-it ## すべてのイメージを作る

# イメージは事前に image-it か別の手段で作っておく
test-it: $(GO_RUN_DEPS) ## 結合テストを実行する
	IT_IMAGE=$(IT_IMAGE) $(GO_RUN) go test -v -tags integration -count=1 ./test/integration/...

it: image-it test-it ## 結合テスト用のイメージを作り、結合テストを実行する

# 新規ボリュームは root 所有なので、ホストの uid/gid で書けるようにする
docker-cache-volume: ## Go キャッシュ用ボリュームを作り、所有者を現在のユーザにする
	docker run --rm --user 0 -v $(GO_CACHE_VOLUME):$(CONTAINER_CACHE_DIR) $(GO_IMAGE) \
		chown $(shell id -u):$(shell id -g) $(CONTAINER_CACHE_DIR)

docker-remove-cache-volume: ## Go キャッシュ用ボリュームを削除する
	docker volume rm $(GO_CACHE_VOLUME) >/dev/null 2>&1 || true

# 秘密情報は -e 名前 で渡し、値をコマンドラインに展開しない
# AWS profile は aws CLI が読む AWS_PROFILE に任せる（make register AWS_PROFILE=xxx でも AWS_PROFILE=xxx make register でも効く）
# aws が失敗したら docker run へ進まないよう、代入と export を分ける
register: ## Discord に Bot のコマンドを登録する
	@DISCORD_BOT_TOKEN=$$(aws ssm get-parameter --region $(AWS_REGION) --name $(BOT_TOKEN_PARAMETER_NAME) --with-decryption --query Parameter.Value --output text) && \
	export DISCORD_BOT_TOKEN && \
	docker run --rm -e DISCORD_BOT_TOKEN $(REGISTER_IMAGE)

lint: $(GO_RUN_DEPS) ## Lint CloudFormation templates and GitHub workflows
	docker run --rm -e UV_PROJECT_ENVIRONMENT=/tmp/venv -e UV_PYTHON_DOWNLOADS=never -v "$(CURDIR)":/work -w /work $(UV_IMAGE) uv run --locked cfn-lint cfn/*.yaml
	$(GO_RUN) go run github.com/rhysd/actionlint/cmd/actionlint@$(ACTIONLINT_VERSION) .github/workflows/*.yml
