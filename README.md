# Minecraft Discord Bridge

Links Discord guilds to Minecraft servers: guild admins manage whitelists via slash commands, the operator keeps control via a local JSON socket.

## Configuration

See `config.toml.sample`. Required per server: RCON `network`/`address`/`password` (or env `RCON_PASS_<name>`), optional `whitelist_path` (for reliable removal), `bedrock_prefix` (default `.`). Discord token via env `DISCORD_TOKEN`, admin guild via `DISCORD_ADMIN_GUILD_ID`. The bot needs the Server Members intent and a role above the management roles it grants.

## Usage

- `/token create <srv> <name> [max_uses] [ttl_days]` — admin guild only. Opaque 128-bit token, **single-use and non-expiring by default**; `max_uses 0` = unlimited, `ttl_days` = expiry.
- `/bridge-link <token> <role> [channel] [join]` — consume a token to link a guild; `join` (default off) gates `/join`.
- `/whitelist <add|remove|list> <username> [bedrock]` — needs the management role, usable only in the linked channel if set. Java players are validated via Mojang and added by UUID; Bedrock players by prefixed gamertag. Removal edits `whitelist.json` (works for renamed/Bedrock players) and reloads.
- `/token list` / `/token revoke` / `/links list` / `/links unlink` — admin guild only.

## Management socket

One JSON request per line, one JSON response per line. Requests: `{"v":1,"op":"...",...}` with fields `server`, `name`, `token`, `guild_id`, `username`, `bedrock`, `max_uses`, `ttl_days`, `join_enabled`. Responses: `{"ok":true,"data":...}`, `{"ok":true,"result":"..."}` (Minecraft server replies), or `{"ok":false,"error":"..."}`.

Ops: `status`, `invite.create`, `invite.list`, `invite.revoke`, `links.list`, `links.unlink`, `links.set_join`, `whitelist.list`, `whitelist.add`, `whitelist.remove`.

```console
$ echo '{"v":1,"op":"invite.create","server":"my-server","name":"AdminTeam","ttl_days":14}' | socat - UNIX-CONNECT:/run/minecraft-discord-bridge/bridge.sock
```

Connections require the bridge UID, root, or a UID in `bridge.socket_allowed_uids`.

## Layout

`cmd/minecraft-discord-bridge/` entry point · `internal/{config,store,rcon,mojang,engine,mgmt,bot}` — dependencies flow one way into `engine`, which owns the domain logic. Database migrations apply automatically on startup.

## License

0BSD (BSD Zero Clause License)
