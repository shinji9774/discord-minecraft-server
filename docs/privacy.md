---
title: プライバシー
nav_order: 5
---

# プライバシー

保存するデータと、保存先、期間です。

| 保存するもの | 保存先 | 期間 |
|---|---|---|
| 接続元の IPv4 と Discord ユーザー ID、登録時刻 | S3（利用者ごとに 1 件） | 接続許可は登録から 90 日で失効します。期限切れの記録は、次回の `/mc start` で削除します |
| 上記 IP の通信許可 | Security Group | 上と同じ |
| 登録ページのリンク用の情報（Discord ユーザー ID と期限） | S3 | リンクの有効期限は 10 分。1 日後に削除します |
| 登録ログ（Discord ユーザー ID と IP） | CloudWatch Logs | 30 日 |
| Minecraft アカウント名、UUID、Discord ユーザー ID | S3 | 管理者が登録を解除するまで |

[目次に戻る](index.md)
