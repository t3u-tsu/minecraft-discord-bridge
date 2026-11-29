# Minecraft Discord Bridge

NixOS 運用に最適化された、Go 製の Minecraft・Discord 連携ツールです。Discord サーバーとマイクラ鯖を紐付け、ギルド管理者がスラッシュコマンドでホワイトリストを運用できるようにしつつ、運用者はローカルの管理ソケットで全体を制御できます。

## 主な機能

- **マルチテナント管理**: 招待トークン方式で、複数の Discord サーバーから特定のマイクラ鯖を管理。
- **使用回数・有効期限つき招待**: トークンは 128bit の不透明な値。既定で 1 回のみ使用可能で、使用回数上限 (`max_uses`, 0 = 無制限) と有効期限 (`ttl_days`) を発行時に指定できる。
- **ロールベースの権限管理**: リンク時に指定した「管理ロール」保持者のみがコマンドを実行可能。
- **チャンネル制限**: コマンドを実行できるチャンネルを 1 つに限定可能。
- **参加表明システム (無効化可能)**: `/join` で管理ロールを自動付与。リンク単位でオフにできる。
- **ホワイトリスト操作**: Discord での追加・削除・一覧。Bedrock (Xbox) プレイヤーに対応。
- **UUID による追加**: Java 版は Mojang API で検証して UUID 指定で追加。Bedrock はプレフィックスつきゲーマータグで追加。
- **確実な削除**: `whitelist.json` を直接編集してリロード。改名済みや Bedrock プレイヤーも確実に削除できる。
- **RCON 対応**: TCP と Unix ドメインソケットに対応し、分割応答も結合する。
- **管理用ソケット**: Unix ソケット上のバージョン付き JSON プロトコル。接続元 UID を SO_PEERCRED で検証。
- **自動マイグレーション**: データベースのスキーマ変更を起動時に自動適用。

## ディレクトリ構成

```
cmd/minecraft-discord-bridge/   エントリポイント・配線
internal/config/                TOML 設定，環境変数上書き，検証
internal/store/                 SQLite スキーマ・マイグレーション・招待・リンク
internal/rcon/                  Source RCON クライアント
internal/mojang/                Mojang プロフィール API クライアント
internal/engine/                ドメインロジック: 招待・ホワイトリスト操作
internal/mgmt/                  管理ソケット (JSON プロトコル v1)
internal/bot/                   Discord スラッシュコマンド表面
```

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
`config.toml` (`config.toml.sample` 参照) に RCON 情報を記述し、バイナリを起動します。

### 4. サーバーの紐付け
1. 管理サーバーでトークンを発行:
   `/token create server:my-server name:管理チームA`
2. 管理を任せたいサーバーでリンクを実行:
   `/bridge-link token:<トークン> role:@管理者ロール [channel:#チャンネル]`
3. **重要**: サーバーのロール設定で、Bot 自身のロール（`minecraft-bridge` 等）を、**管理ロールよりも上に配置**してください。

トークンは既定で **1 回**しかリンクに使用できません。発行時に `max_uses`（0 = 無制限）や `ttl_days`（有効日数）を指定できます。

## コマンド一覧

### Discord スラッシュコマンド
- `/help`: 使い方を表示。
- `/token create <srv> <name> [max_uses] [ttl_days]`: [管理サーバー限定] 名前付きトークンを発行（既定: 1 回・無期限）。
- `/token list`: [管理サーバー限定] トークンと使用状況を一覧表示。
- `/token revoke <token>`: [管理サーバー限定] トークンを無効化。
- `/links list`: [管理サーバー限定] 連携中のサーバーを一覧表示。
- `/links unlink <guild_id>`: [管理サーバー限定] 指定したサーバーの連携を解除。
- `/bridge-link <token> <role> [channel] [join]`: Discord サーバーとマイクラ鯖を紐付け。`join`（既定: ON）は `/join` によるロール付与を許可するか。
- `/join`: 管理ロールを取得（リンクで無効化されている場合は不可）。
- `/whitelist add <username> [bedrock]`: プレイヤーを追加。Xbox ゲーマータグは `bedrock` を指定。
- `/whitelist remove <username>`: プレイヤーを削除（改名済み・Bedrock 対応）。
- `/whitelist list`: ホワイトリストを表示。

### 管理用 Unix ソケット

1 行 1 リクエスト、1 応答も 1 行の JSON です。

リクエストフィールド: `v`（プロトコルバージョン，現在は `1`）, `op`，および各 op の引数（`server`, `name`, `token`, `guild_id`, `username`, `bedrock`, `max_uses`, `ttl_days`, `join_enabled`）。

応答: 構造化データは `{"v":1,"ok":true,"data":...}`，Minecraft サーバーからの応答テキスト（ホワイトリスト操作）は `{"v":1,"ok":true,"result":"..."}`，失敗時は `{"v":1,"ok":false,"error":"..."}`。

op 一覧: `status`, `invite.create`, `invite.list`, `invite.revoke`, `links.list`, `links.unlink`, `links.set_join`, `whitelist.list`, `whitelist.add`, `whitelist.remove`。

```console
$ echo '{"v":1,"op":"invite.create","server":"my-server","name":"AdminTeamA","ttl_days":14}' | socat - UNIX-CONNECT:/run/minecraft-discord-bridge/bridge.sock
{"v":1,"ok":true,"data":{"token":"..."}}

$ echo '{"v":1,"op":"whitelist.add","server":"my-server","username":"Gamertag","bedrock":true}' | socat - UNIX-CONNECT:/run/minecraft-discord-bridge/bridge.sock
{"v":1,"ok":true,"result":"Added Gamertag to the whitelist"}
```

接続は、ブリッジ自身の UID・root・`bridge.socket_allowed_uids` のいずれかでない限り拒否されます。

## ライセンス

0BSD (BSD Zero Clause License)
