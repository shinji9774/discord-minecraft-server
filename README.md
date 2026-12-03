# discord-minecraft-server

Discord の `/mc` コマンドで、AWS Fargate 上の Minecraft Java Edition サーバ（バニラ）を起動・停止する Bot です。

- `/mc start` — サーバを起動し、接続できるようになったら接続先をチャンネルに通知します。
- `/mc stop` — サーバを止めます。接続中のプレイヤーがいれば、ゲーム内で予告してから 30 秒後に止めます。
- `/mc status` — 状態と、稼働中なら接続先を返します。
- `/mc join` — 接続元の IP アドレスを登録するリンクを受け取ります。現在の接続許可と有効期限も返します。
- `/whitelist add <アカウント名> <Discord ユーザー>`・`/whitelist remove <アカウント名>`・`/whitelist list`: サーバに参加できる Minecraft アカウントと、その持ち主の Discord ユーザーを管理します（既定では管理者だけが使えます）。

停止中は、時間で課金される計算資源・固定 IP・ロードバランサを持ちません。

## 知っておくこと（制約）

- **停止するとワールドは消えます。** 起動するたびに新しいワールドになります。
- ホワイトリストが有効です。`/whitelist add` で登録したアカウントだけがログインできます。導入直後は空なので、登録するまで誰もログインできません。
- ゲームポートには、`/mc join` で登録した IP アドレスからだけ届きます（「接続のしかた」を参照）。
- 接続許可は全体で 60 件までです。Minecraft サーバの Security Group には、ほかの inbound ルールを手で足さないでください。ルール数の上限に達し、登録やサーバの起動に失敗します。
- 接続先の IP アドレスは起動のたびに変わります。
- 既定では Fargate Spot で動くため、AWS の都合で中断されることがあります（「実行基盤の切り替え」を参照）。

## 接続のしかた

初めて接続する前に、次の手順で接続元の IP アドレスを登録します。

1. 管理者に Minecraft のアカウント名を伝え、`/whitelist add <アカウント名> <Discord ユーザー>` で登録してもらいます。
2. サーバが稼働中のときに `/mc join` を実行します。停止中なら `/mc start` で起動し、起動完了の通知が届いてから実行します。
3. 返ってきたリンクを、ゲームを遊ぶ端末と同じ回線のブラウザで開き、表示された IP アドレスを確かめて登録します。リンクは 10 分間有効で、1 回だけ使えます。
4. Minecraft から、起動完了の通知にある接続先へ接続します。

接続許可は登録から 90 日で失効します。失効したら、もう一度 `/mc join` から登録します。

### 登録しても接続できないとき

次の原因が考えられます。サーバが稼働中に `/mc join` を実行すると、現在の接続許可（IP アドレスと有効期限）を確認できます。

- ブラウザとゲームで送信元の IP アドレスが違う（VPN やプロキシを片方だけで使っている、など）。
- 登録した後に、回線の IP アドレスが変わった。
- 接続許可が失効した（登録から 90 日）。
- リンクが失効した（発行から 10 分を過ぎた、または一度使った）。もう一度 `/mc join` でリンクを受け取ります。
- 管理者による `/whitelist add` の登録がない。このとき `/mc join` は「接続するには管理者による登録が必要です」と返します。

### 同じ IP アドレスを共有する人

接続許可は IP アドレスごとに与えます。同じ IP アドレスを共有する他の人（同じ家庭の回線、携帯回線の共有アドレスなど）の通信もサーバに届きます。ログインは、ホワイトリストが防ぎます。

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

### 6. 接続許可の機能を導入するとき（一度だけ）

`/mc join` の機能を含む版へ初めて更新するときは、次の順で行います。

1. `/mc stop` でサーバを停止した状態で、3・4 の手順でスタックを更新します。
2. 「コマンド登録」の手順で、コマンドを登録し直します（`make image-register register`）。
3. 管理者が、既存の登録を紐づけ直します（「ホワイトリストの登録（管理者）」を参照）。
4. サーバを起動し、利用者がそれぞれ `/mc join` で登録します。

導入直後は、接続許可が 1 件もありません。既存の利用者も、登録するまで接続できません。以降も、スタックの更新はサーバを停止している間に行ってください。

導入した後、次を確かめます。

- 登録していない回線から、ゲームポートへ届かないこと。
- IPv6 だけの回線から、登録ページへ届かないこと。
- `/mc join` のリンクから登録でき、その回線から接続できること（Security Group のルールを追加・削除する権限が足りていることの確認を兼ねます）。
- スタックをもう一度更新しても、登録済みの接続許可（Security Group のルール）が消えないこと。
- ヘルスチェックを有効にしたまま、接続者がいなければ自動で停止すること。
- `/whitelist list` を実行しても、一覧に表示された Discord ユーザーに通知が届かないこと。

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

## ホワイトリストの登録（管理者）

`/whitelist add` では、Minecraft のアカウント名と、その持ち主の Discord ユーザーの両方を指定します。Bot は、`/mc join` を実行した Discord ユーザーがホワイトリストに紐づいているかを見て、リンクを発行します。

`/mc join` の機能を導入する前からある登録には、Discord ユーザーが紐づいていません。`/whitelist remove <アカウント名>` で外してから、`/whitelist add <アカウント名> <Discord ユーザー>` で登録し直してください。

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
