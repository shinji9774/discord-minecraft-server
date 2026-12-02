# discord-minecraft-server

Discord の `/mc` コマンドで、AWS Fargate 上の Minecraft Java Edition サーバ（バニラ）を起動・停止する Bot です。

- `/mc start` — サーバを起動し、接続できるようになったら接続先をチャンネルに通知します。
- `/mc stop` — サーバを止めます。接続中のプレイヤーがいれば、ゲーム内で予告してから 30 秒後に止めます。
- `/mc status` — 状態と、稼働中なら接続先と人数を返します。
- `/whitelist add <アカウント名>`・`/whitelist remove <アカウント名>`・`/whitelist list`: サーバに参加できる Minecraft アカウントを管理します（既定では管理者だけが使えます）。

停止中は、時間で課金される計算資源・固定 IP・ロードバランサを持ちません。

## 知っておくこと（制約）

- **停止するとワールドは消えます。** 起動するたびに新しいワールドになります。
- ホワイトリストが有効です。`/whitelist add` で登録したアカウントだけが接続できます。導入直後は空なので、登録するまで誰も接続できません。
- 接続先の IP アドレスは起動のたびに変わります。
- 既定では Fargate Spot で動くため、AWS の都合で中断されることがあります（「実行基盤の切り替え」を参照）。

## 前提

- 東京リージョン（`ap-northeast-1`）を使える AWS アカウントと、管理者権限の AWS CLI
- AWS アカウントに GitHub Actions の OIDC プロバイダが作成済みであること
- このリポジトリを置いた GitHub リポジトリ
- Docker（`make` の各ターゲットは Docker の中で Go を動かします）
- 共有ネットワーク aws-network-base のスタックを配備済みであること。Minecraft サーバのタスクのサブネットとセキュリティグループは、そのスタックの VPC の中に作る。配備の手順と参加の仕組みは、aws-network-base リポジトリの README.md を参照。

## Discord アプリケーションの作成

1. [Discord Developer Portal](https://discord.com/developers/applications) で **New Application** を押し、アプリケーションを作ります。
2. **General Information** の **Public Key** を控えます（配備で GitHub の Secret `DISCORD_PUBLIC_KEY` に登録します）。
3. **Bot** で **Reset Token** を押し、表示された Bot トークンを SSM Parameter Store に SecureString で登録します。トークンはリポジトリやチャットに貼らないでください。

   ```bash
   aws ssm put-parameter --region ap-northeast-1 \
     --name /discord-minecraft-server/bot-token --type SecureString --value '<Bot トークン>'
   ```

4. **Installation** の **Install Link** で、**Guild Install** の scope に `bot` を、Permissions に **View Channels** と **Send Messages** を選びます（権限の値は `3072`）。表示された URL を開き、Bot を Discord サーバに追加します。
5. Bot は、コマンドを実行するチャンネルで「チャンネルを見る」「メッセージを送信」ができる必要があります。チャンネルの権限で Bot のロールを拒否していないか確かめてください。

## Bot を追加できるサーバの制限

既定では、URL を知っていれば誰でも Bot を自分のサーバに追加できます。必ず次を行ってください。

1. Developer Portal の **Bot** で **Public Bot** をオフにします。オフにすると、アプリケーションの所有者（とチーム）だけが Bot を追加できます。
2. **Installation** の **Installation Contexts** で **User Install** のチェックを外し、**Guild Install** だけにします。

## 配備

### 1. 土台のスタックを作る（初回だけ）

ECR リポジトリと、GitHub Actions が使うリリース用ロールを作ります。`GitHubRepository` の値は次のコマンドで作れます。

```bash
gh api repos/<owner>/<repo> --jq '"\(.owner.login)@\(.owner.id)/\(.name)@\(.id)"'
```

```bash
aws cloudformation deploy --region ap-northeast-1 \
  --stack-name discord-minecraft-server-bootstrap \
  --template-file cfn/bootstrap.yaml \
  --capabilities CAPABILITY_IAM \
  --parameter-overrides \
    GitHubRepository='<上のコマンドの出力>' \
    GitHubOidcProviderArn='<OIDC プロバイダの ARN>'
aws cloudformation describe-stacks --region ap-northeast-1 \
  --stack-name discord-minecraft-server-bootstrap --query 'Stacks[0].Outputs'
```

### 2. GitHub に Secrets と Variables を登録する（初回だけ）

| 種類 | 名前 | 値 |
|------|------|----|
| Secret | `AWS_RELEASE_ROLE_ARN` | 土台のスタックの Output `ReleaseRoleArn` |
| Secret | `DISCORD_PUBLIC_KEY` | Discord アプリケーションの Public Key |
| Variable | `APP_STACK_NAME` | `discord-minecraft-server` |
| Variable | `LAMBDA_IMAGE_NAME` | `lambda-container/discord-minecraft-server` |
| Variable | `MINECRAFT_IMAGE_NAME` | `discord-minecraft-server/minecraft` |
| Variable | `CAPACITY_PROVIDER` | 任意。`FARGATE_SPOT`（既定）または `FARGATE` |

### 3. リリースする

`main` の最新のコミットに `vX.Y.Z` 形式のタグを付けて push します。

```bash
git tag v1.0.0
git push origin v1.0.0
```

GitHub Actions がテストを通した後、2 つのイメージを ECR に push し、CloudFormation の変更セットを作ります（変更セットはまだ実行されません）。ワークフローの Summary に変更内容が出ます。

### 4. 変更セットを実行する

CloudFormation コンソールでスタック `discord-minecraft-server` の変更セット（名前は `release-v1-0-0` の形）を開き、内容を確かめてから **Execute change set** を押します。CLI なら次のとおりです。

```bash
aws cloudformation execute-change-set --region ap-northeast-1 \
  --stack-name discord-minecraft-server --change-set-name release-v1-0-0
```

### 5. Interactions Endpoint URL を設定する（初回だけ）

スタックの Output `FunctionUrl` を、Developer Portal の **General Information** の **Interactions Endpoint URL** に貼って保存します。Discord が署名つきの確認リクエストを送り、Bot が応答できれば保存できます。

## コマンド登録

`/mc` を Discord に登録します（初回と、コマンドの定義を変えたとき）。SSM から Bot トークンを読んで登録用のイメージに渡します。

```bash
make image-register register
```

登録はグローバルコマンドなので、Discord クライアントに表示されるまで少し時間がかかることがあります。

## 操作できる人の制限

Discord サーバの **サーバー設定 → 連携サービス（Integrations）** で Bot を選び、**コマンド** の `/mc` の権限を設定します。

- 既定の「@everyone」を拒否し、使ってよいロールだけを許可します。
- 使えるチャンネルも同じ画面で制限できます。通知は `/mc` を実行したチャンネルに投稿されます。

`/whitelist` は、既定では Discord サーバの管理者権限を持つ人だけが使えます。ほかの人にも使わせるときは、同じ画面で `/whitelist` の権限にそのロールを許可します。`/whitelist` を全員に開放すると、誰でもホワイトリストを変えられる点に注意してください。

## 中断の回数の調べ方

Fargate Spot の中断で止まると、Bot は `SpotInterrupted` という語を含む通知を投稿します。Discord サーバの検索で `SpotInterrupted` を検索し、ヒットした件数が中断の回数です（期間は `after:`・`before:` で絞れます）。

中断が多いと感じたら、次の「実行基盤の切り替え」で Fargate（オンデマンド）に切り替えてください。

## 実行基盤の切り替え

GitHub の Variable `CAPACITY_PROVIDER` を `FARGATE`（オンデマンド）または `FARGATE_SPOT` に変え、新しいタグでリリースして変更セットを実行します。次の起動から新しい基盤で動きます。稼働中のサーバには影響しません。

## Minecraft の版の上げ方

1. `minecraft/Dockerfile` の `VERSION` を新しい版に変えます。土台のイメージ（`FROM itzg/minecraft-server:<タグ>`）が新しい版に対応していなければ、タグも上げます。`stable`・`latest` は使わないでください。
2. ローカルで起動試験をします。

   ```bash
   make minecraft-test
   ```

3. PR を作り、CI の起動試験（`minecraft` ジョブ）が通ったらマージします。
4. 「配備」の 3・4 の手順でリリースし、変更セットを実行します。次の起動から新しい版で動きます。

## 開発

| コマンド | 内容 |
|----------|------|
| `make vet test` | 静的検査と単体テスト |
| `make it` | イメージを作って結合テスト（fake の AWS と Discord を使う） |
| `make lint` | CloudFormation テンプレートとワークフローの検査 |
| `make minecraft-test` | Minecraft イメージの起動試験 |
| `make help` | ターゲットの一覧 |

cfn-lint の版は `uv.lock` で固定しています。更新は `uv lock --upgrade-package cfn-lint` で行います。
