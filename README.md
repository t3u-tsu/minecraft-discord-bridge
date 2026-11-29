# Minecraft Discord Bridge

A Minecraft-Discord integration tool written in Go, optimized for NixOS. It links Discord guilds to Minecraft servers so guild admins can manage whitelists via slash commands, while the operator keeps full control through a local management socket.

## Key Features

- **Multi-tenant management**: link Discord guilds to specific Minecraft servers using invitation tokens.
- **Usage-limited invitations**: opaque 128-bit tokens; each token allows one link by default, with optional use limits (`max_uses`, 0 = unlimited) and expiry (`ttl_days`).
- **Role-based access control**: commands require a management role set at link time.
- **Channel restriction**: limit guild commands to one channel.
- **Optional onboarding**: `/join` grants the management role and can be disabled per link.
- **Whitelist operations**: add/remove/list via Discord, with Bedrock (Xbox) support.
- **UUID-based adds**: Java players are validated via the Mojang API and added by UUID; Bedrock players are added by their prefixed gamertag.
- **Reliable removal**: direct `whitelist.json` editing ensures renamed or Bedrock players can be removed, then the server whitelist is reloaded.
- **Native RCON**: TCP or Unix domain socket, with fragmented response assembly.
- **Management socket**: versioned JSON protocol over a Unix socket, filtered by peer UID (SO_PEERCRED).
- **Auto-migration**: database schema updates are applied automatically on startup.

## Layout

```
cmd/minecraft-discord-bridge/   entry point and wiring
internal/config/                TOML config, env overrides, validation
internal/store/                 SQLite schema, migrations, invitations, links
internal/rcon/                  Source RCON client
internal/mojang/                Mojang profile API client
internal/engine/                domain logic: invites, whitelist operations
internal/mgmt/                  management socket (JSON protocol v1)
internal/bot/                   Discord slash-command surface
```

## Getting Started

### 1. Create a Discord Bot
1. Go to the [Discord Developer Portal](https://discord.com/developers/applications).
2. Create an application and navigate to the **Bot** tab.
3. **Important**: enable **Server Members Intent** under Privileged Gateway Intents.

### 2. Invite the Bot
1. Use the **OAuth2 URL Generator**.
2. Select `bot` and `applications.commands` scopes.
3. Grant `Manage Roles` and `Send Messages` permissions.

### 3. Setup and Pair
1. Configure `config.toml` (see `config.toml.sample`) and start the binary.
2. Issue a token on your admin server: `/token create server:my-server name:AdminTeamA`
3. Link a target server: `/bridge-link token:<TOKEN> role:@AdminRole [channel:#channel]`
4. **Important**: in your Discord server settings, ensure the bot's own role (e.g. `minecraft-bridge`) is positioned **above** the management role.

By default a token allows **one** link. Pass `max_uses` (0 = unlimited) or `ttl_days` to `/token create` when issuing it.

## Commands

### Discord slash commands
- `/help`: display usage instructions.
- `/token create <srv> <name> [max_uses] [ttl_days]`: [Admin Only] issue a named token (default: 1 use, no expiry).
- `/token list`: [Admin Only] list tokens with their usage counts.
- `/token revoke <token>`: [Admin Only] revoke a token.
- `/links list`: [Admin Only] list all linked Discord guilds.
- `/links unlink <guild_id>`: [Admin Only] terminate a link with a guild.
- `/bridge-link <token> <role> [channel] [join]`: link a guild and set its management role/channel. `join` (default: on) controls whether `/join` grants the role.
- `/join`: request the management role (unless disabled for the link).
- `/whitelist add <username> [bedrock]`: add a player; set `bedrock` for Xbox gamertags.
- `/whitelist remove <username>`: remove a player (works for renamed and Bedrock players).
- `/whitelist list`: list whitelisted players.

### Management socket

Each line is one JSON request; each reply is one JSON response.

Request fields: `v` (protocol version, currently `1`), `op`, and the op's arguments (`server`, `name`, `token`, `guild_id`, `username`, `bedrock`, `max_uses`, `ttl_days`, `join_enabled`).

Responses: `{"v":1,"ok":true,"data":...}` for structured results, `{"v":1,"ok":true,"result":"..."}` for Minecraft server replies (whitelist operations), and `{"v":1,"ok":false,"error":"..."}` on failure.

Operations: `status`, `invite.create`, `invite.list`, `invite.revoke`, `links.list`, `links.unlink`, `links.set_join`, `whitelist.list`, `whitelist.add`, `whitelist.remove`.

```console
$ echo '{"v":1,"op":"invite.create","server":"my-server","name":"AdminTeamA","ttl_days":14}' | socat - UNIX-CONNECT:/run/minecraft-discord-bridge/bridge.sock
{"v":1,"ok":true,"data":{"token":"..."}}

$ echo '{"v":1,"op":"whitelist.add","server":"my-server","username":"Gamertag","bedrock":true}' | socat - UNIX-CONNECT:/run/minecraft-discord-bridge/bridge.sock
{"v":1,"ok":true,"result":"Added Gamertag to the whitelist"}
```

Connections are rejected unless the peer UID is the bridge process itself, root, or listed in `bridge.socket_allowed_uids`.

## License

0BSD (BSD Zero Clause License)
