# Minecraft Discord Bridge

Discord サーバーとマイクラ鯖を紐付けるツール。ギルド管理者はスラッシュコマンドでホワイトリストを運用し、運用者はローカルの JSON ソケットで全体を制御します。

## 設定

`config.toml.sample` 参照。サーバーごとに RCON の `network`/`address`/`password`（環境変数 `RCON_PASS_<name>` でも可）、省略可の `whitelist_path`（確実な削除用）と `bedrock_prefix`（既定 `.`）。Discord トークンは `DISCORD_TOKEN`、管理ギルドは `DISCORD_ADMIN_GUILD_ID`。Bot には Server Members Intent と、付与する管理ロールより上のロールが必要です。

## 使い方

- `/token create <srv> <name> [max_uses] [ttl_days]` — 管理ギルド限定。不透明な 128bit トークンで、**既定は 1 回のみ・無期限**。`max_uses 0` = 無制限、`ttl_days` = 有効期限。
- `/bridge-link <token> <role> [channel] [join]` — トークンを消費してギルドをリンク。`join`（既定 OFF）は `/join` の可否。
- `/whitelist <add|remove|list> <username> [bedrock]` — 管理ロール必須、チャンネル制限設定時はそのチャンネルのみ。Java 版は Mojang 検証の上 UUID で追加、Bedrock はプレフィックスつきゲーマータグで追加。削除は `whitelist.json` 直接編集（改名済み・Bedrock 対応）＋リロード。
- `/token list` / `/token revoke` / `/links list` / `/links unlink` — 管理ギルド限定。

## 管理用ソケット

1 行 1 リクエスト・1 応答の JSON。リクエスト: `{"v":1,"op":"...",...}`（フィールド: `server`, `name`, `token`, `guild_id`, `username`, `bedrock`, `max_uses`, `ttl_days`, `join_enabled`）。応答: `{"ok":true,"data":...}`、Minecraft サーバー応答は `{"ok":true,"result":"..."}`、失敗は `{"ok":false,"error":"..."}`。

op 一覧: `status`, `invite.create`, `invite.list`, `invite.revoke`, `links.list`, `links.unlink`, `links.set_join`, `whitelist.list`, `whitelist.add`, `whitelist.remove`。

```console
$ echo '{"v":1,"op":"invite.create","server":"my-server","name":"AdminTeam","ttl_days":14}' | socat - UNIX-CONNECT:/run/minecraft-discord-bridge/bridge.sock
```

接続にはブリッジ自身の UID・root・`bridge.socket_allowed_uids` 内の UID が必要です。

## 構成

`cmd/minecraft-discord-bridge/` エントリポイント · `internal/{config,store,rcon,mojang,engine,mgmt,bot}` — 依存は一方向に `engine`（ドメインロジック）へ流れます。DB マイグレーションは起動時に自動適用。

## ライセンス

0BSD (BSD Zero Clause License)
