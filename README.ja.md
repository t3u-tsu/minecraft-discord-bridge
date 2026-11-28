# Minecraft Discord Bridge

NixOS 運用に最適化された、Go 製の汎用 Minecraft Discord 連携ツールです。
「この Discord サーバーには、このマイクラ鯖の操作権限をあげる」といったマルチテナント管理が可能です。

## 主な機能

- **マルチテナント管理**: 招待トークン方式で、複数の Discord サーバーから特定のマイクラ鯖を安全に管理。
- **使用回数・有効期限つき招待**: トークンは 128bit の不透明な値。既定では 1 回のみ使用可能で、使用回数上限と有効期限を発行時に指定可能。
- **ロールベースの権限管理**: リンク時に「管理ロール」を指定し、そのロール保持者のみがコマンドを実行可能。
- **チャンネル制限**: コマンドを実行できる Discord チャンネルを特定の場所に限定可能。
- **参加表明システム (無効化可能)**: `/join` コマンドで一般ユーザーに管理ロールを自動付与。リンク単位でオフにできます。
- **リンク済みサーバー管理**: 連携中の Discord サーバーを一覧表示し、必要に応じてリンクを解除可能。
- **ホワイトリスト操作**: Discord スラッシュコマンド (`/whitelist add|remove|list`)。Bedrock (Xbox) プレイヤーも対応。
- **確実な削除機能**: `whitelist.json` を直接編集してリロードする方式を採用。名前を変更したプレイヤーや BE ユーザーも確実に削除可能です。
- **UUID による追加**: Java 版は Mojang API で検証した上で、UUID 指定でホワイトリストに追加します。
- **RCON 対応**: TCP だけでなく、Unix ドメインソケット経由の RCON 通信にも対応。分割された応答も結合します。
- **管理用 Unix ソケット**: サーバーローカルから直接操作が可能な JSON プロトコル (従来のテキスト形式も併存)。
- **ソケットのアクセス制御**: SO_PEERCRED により接続元 UID を検証します。
- **自動マイグレーション**: データベースのスキーマ変更を起動時に自動適用。

---

## チュートリアル: 導入手順

### 1. Discord Bot の作成
1. [Discord Developer Portal](https://discord.com/developers/applications) にアクセス。
2. **New Application** を作成し、左メニューの **Bot** を選択。
3. **Reset Token** を押してトークンを取得。
4. **Privileged Gateway Intents** で `Server Members Intent` を **必ず ON** にします。

### 2. Bot の招待
1. **OAuth2 -> URL Generator** を開きます。
2. **Scopes** で `bot` と `applications.commands` をチェック。
3. **Bot Permissions** で `Manage Roles`, `Send Messages` をチェック。
4. 生成された URL で自分のサーバーに招待。

### 3. 設定と起動
`config.toml` に RCON 情報を記述し、バイナリを起動します。

### 4. サーバーの紐付け
1. 管理サーバー（またはソケット）でトークンを発行:
   `/token create server:my-server name:管理チームA`
2. 管理を任せたいサーバーでリンクを実行:
   `/bridge-link token:<トークン> role:@管理者ロール [channel:#チャンネル]`
3. **重要**: サーバーのロール設定で、Bot 自身のロール（`minecraft-bridge` 等）を、**管理ロールよりも上に配置**してください。

トークンは既定で **1 回**しかリンクに使用できません。発行時に `max_uses`（0 = 無制限）や `ttl_days`（有効日数）を指定できます。

---

## コマンド一覧

### Discord スラッシュコマンド
- `/help`: 使い方を表示。
- `/token create <srv> <name> [max_uses] [ttl_days]`: [管理サーバー限定] 名前付きトークンを発行（既定: 1 回・無期限）。
- `/token list`: [管理サーバー限定] トークンと使用状況を一覧表示。
- `/token revoke <token>`: [管理サーバー限定] トークンを無効化。
- `/links list`: [管理サーバー限定] 連携中のサーバーを一覧表示。
- `/links unlink <guild_id>`: [管理サーバー限定] 指定したサーバーの連携を解除。
- `/bridge-link <token> <role> [channel] [join]`: Discord サーバーとマイクラ鯖を紐付け。`join`（既定: ON）は `/join` によるロール付与を許可するか。
- `/join`: 設定された管理ロールを取得（リンクで無効化されている場合は不可）。
- `/whitelist add <username> [bedrock]`: プレイヤーを追加。Xbox ゲーマータグは `bedrock` を指定。
- `/whitelist remove <username>`: プレイヤーを削除（改名済み・BE 対応）。
- `/whitelist list`: ホワイトリストを表示。

### 管理用 Unix ソケット

1 行 1 リクエストで、v1 JSON リクエストと従来のテキスト形式のどちらも使えます。JSON リクエストは `v` と `op` を持ち、応答は `{"v":1,"ok":true,"data":...,"result":...}` または `{"v":1,"ok":false,"error":...}` です。

JSON の op: `status`, `invite.create`, `invite.list`, `invite.revoke`, `links.list`, `links.unlink`, `links.set_join`, `whitelist.list`, `whitelist.add`, `whitelist.remove`。

```console
$ echo '{"v":1,"op":"invite.create","server":"my-server","name":"AdminTeamA","max_uses":1,"ttl_days":14}' | socat - UNIX-CONNECT:/run/minecraft-discord-bridge/bridge.sock
{"v":1,"ok":true,"data":{"token":"..."}}
```

従来のテキストコマンド（引き続き利用可能）: `invite-create <srv> <name> [max_uses] [ttl_days]`, `invite-list`, `invite-revoke <token>`, `links`, `unlink <guild_id>`, `whitelist <srv> <add|remove|list> [user]`, `status`。

テキスト形式で Bedrock プレイヤーを追加する場合は、設定した `bedrock_prefix`（既定 `.`）を名前の先頭に付けてください。

接続は、ブリッジ自身の UID・root・`bridge.socket_allowed_uids` のいずれかでない限り拒否されます。

## ライセンス

0BSD (BSD Zero Clause License)
