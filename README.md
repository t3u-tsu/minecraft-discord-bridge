# Minecraft Discord Bridge

A versatile Minecraft-Discord integration tool written in Go, optimized for NixOS. It features a multi-tenant management system that allows secure delegation of Minecraft server administration to specific Discord guilds.

## Key Features

- **Multi-tenant Management**: Securely link Discord guilds to specific Minecraft servers using invitation tokens.
- **Usage-limited Invitations**: Tokens are opaque 128-bit values; by default each token can be used once, with optional use limits and expiry.
- **Role-based Access Control**: Require specific Discord roles for administration commands.
- **Channel Restriction**: Limit bot commands to a specific Discord channel for each linked server.
- **Optional Onboarding**: `/join` grants the management role, and can be disabled per link.
- **Link Management**: List all connected Discord guilds and unlink them remotely if necessary.
- **Whitelist Operations**: Manage whitelists via Discord slash commands, including Bedrock (Xbox) players.
- **Reliable Removal**: Direct `whitelist.json` editing ensures that name-changed or Bedrock players can be removed without issues.
- **UUID-based Adds**: Java players are validated via the Mojang API and added by UUID.
- **Native RCON**: Support for RCON over both TCP and Unix Domain Sockets, with fragmented response assembly.
- **Local Management Socket**: Control everything from the server's command line via a JSON protocol (plus a legacy text protocol).
- **Socket Access Control**: Management socket connections are filtered by peer UID (SO_PEERCRED).
- **Auto-Migration**: Database schema updates are automatically applied on startup.

---

## Getting Started

### 1. Create a Discord Bot
1. Go to the [Discord Developer Portal](https://discord.com/developers/applications).
2. Create an application and navigate to the **Bot** tab.
3. **Important**: Enable **Server Members Intent** under Privileged Gateway Intents.

### 2. Invite the Bot
1. Use the **OAuth2 URL Generator**.
2. Select `bot` and `applications.commands` scopes.
3. Grant `Manage Roles` and `Send Messages` permissions.

### 3. Setup and Pair
1. Configure `config.toml` and start the binary.
2. Issue a token on your admin server: `/token create server:my-server name:AdminTeamA`
3. Link a target server: `/bridge-link token:<TOKEN> role:@AdminRole [channel:#channel]`
4. **Important**: In your Discord server settings, ensure the bot's own role (e.g., `minecraft-bridge`) is positioned **above** the management role.

By default a token allows **one** link. Pass `max_uses` (0 = unlimited) or `ttl_days` to `/token create` when issuing it.

---

## Commands

### Discord Slash Commands
- `/help`: Display usage instructions.
- `/token create <srv> <name> [max_uses] [ttl_days]`: [Admin Only] Issue a named token (default: 1 use, no expiry).
- `/token list`: [Admin Only] List active tokens with their usage counts.
- `/token revoke <token>`: [Admin Only] Revoke a token.
- `/links list`: [Admin Only] List all linked Discord guilds.
- `/links unlink <guild_id>`: [Admin Only] Terminate a link with a guild.
- `/bridge-link <token> <role> [channel] [join]`: Link a guild and set its management role/channel. `join` (default: on) controls whether `/join` grants the role.
- `/join`: Request the management role (unless disabled for the link).
- `/whitelist add <username> [bedrock]`: Add a player; set `bedrock` for Xbox gamertags.
- `/whitelist remove <username>`: Remove a player (works for renamed and Bedrock players).
- `/whitelist list`: List whitelisted players.

### Management Socket

Each line is either a v1 JSON request or a legacy text command. JSON requests carry `v` and `op` fields; responses are `{"v":1,"ok":true,"data":...,"result":...}` or `{"v":1,"ok":false,"error":...}`.

JSON ops: `status`, `invite.create`, `invite.list`, `invite.revoke`, `links.list`, `links.unlink`, `links.set_join`, `whitelist.list`, `whitelist.add`, `whitelist.remove`.

```console
$ echo '{"v":1,"op":"invite.create","server":"my-server","name":"AdminTeamA","max_uses":1,"ttl_days":14}' | socat - UNIX-CONNECT:/run/minecraft-discord-bridge/bridge.sock
{"v":1,"ok":true,"data":{"token":"..."}}
```

Legacy text commands (still accepted): `invite-create <srv> <name> [max_uses] [ttl_days]`, `invite-list`, `invite-revoke <token>`, `links`, `unlink <guild_id>`, `whitelist <srv> <add|remove|list> [user]`, `status`.

For Bedrock players over the legacy text protocol, prefix the name with the configured `bedrock_prefix` (default `.`).

Connections are rejected unless the peer UID is the bridge process itself, root, or listed in `bridge.socket_allowed_uids`.

## License

0BSD (BSD Zero Clause License)
