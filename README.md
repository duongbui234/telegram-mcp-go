# telegram-mcp-go

A Go MCP server for an existing Telegram user account, built with gotd and the official MCP Go SDK. The compatibility target is [chigwell/telegram-mcp](https://github.com/chigwell/telegram-mcp/tree/db0b1944bb396c538b75e9e7befe54013c64a737).

**Phase 0 implements 2 of 166 tools.** Both are read-only. Chat history, message search, sending files and other Telegram actions are planned.

| Tool | Result |
| --- | --- |
| `get_me` | JSON profile with ID, name, type and optional username and phone |
| `list_accounts` | One line per account with label, name, phone and presence |

Both tools accept an optional `account` label. With multiple accounts, an omitted label queries all in parallel. A partial failure preserves successful results. Profile fields are untrusted and can contain personal information. Only connect clients that should see this data.

## First run

Use Go 1.26 or later. Run these commands in a private terminal.

```sh
go build .
# Linux
config="${XDG_CONFIG_HOME:-$HOME/.config}/telegram-mcp-go"
mkdir -p "$config"
touch "$config/.env"
chmod 600 "$config/.env"
${EDITOR:-vi} "$config/.env"
```

Set `TELEGRAM_API_ID` and `TELEGRAM_API_HASH` from [Telegram API development tools](https://my.telegram.org/apps) as KEY=value lines. Set `TELEGRAM_EXPOSED_TOOLS=read-only` to keep future write tools disabled. Environment variables take priority. The server reads .env only in its user configuration directory, so a project cannot supply its own settings through the working directory. On macOS use `~/Library/Application Support/telegram-mcp-go`, on Windows use `%AppData%\telegram-mcp-go`.

```sh
./telegram-mcp-go login
# Alternatively scan with Telegram > Devices > Link Desktop Device
./telegram-mcp-go login --qr
```

Phone, login code and two-step password prompts hide input. Keep the QR code and the entire sessions directory private. The default session is `sessions/default.json` in the configuration directory. Unix permissions are 0700 on the directory and 0600 on newly created session files. On Windows use a private user profile with restricted file permissions. Never share a session, paste it into chat or include it in a bug report.

Configure the MCP client to run the absolute path to the binary with no arguments for stdio. The server will not prompt for login. Confirm that the client lists the two tools, then call `get_me` with `{}` and verify the account. On startup the server fetches up to 100 recent dialogs to populate an in-memory peer cache.

## Accounts

- For a second account set `TELEGRAM_SESSION_NAME_WORK=work`, run `./telegram-mcp-go login --label work` and retain that setting for the server. Set `TELEGRAM_SESSION_NAME=default` to include the original account alongside labelled sessions. Names are simple filenames inside the sessions directory. Labels are lowercased and hyphens become underscores.
- `TELEGRAM_EXPECTED_USERNAME` checks identity before serving. Set per-account values with suffixes such as `_WORK`. Device settings include `TELEGRAM_DEVICE_MODEL`, `TELEGRAM_SYSTEM_VERSION`, `TELEGRAM_APP_VERSION`, `TELEGRAM_LANG_CODE`, `TELEGRAM_SYSTEM_LANG_CODE` and `TELEGRAM_LANG_PACK`.
- An authorized Telethon `TELEGRAM_SESSION_STRING` or `TELEGRAM_SESSION_STRING_WORK` loads in memory. A default `TELEGRAM_SESSION_STRINGS` pool takes precedence over the unsuffixed string. Separate independent sessions for the same account with commas, semicolons or whitespace. Each process locks one free slot locally.
- Leave `TELEGRAM_SESSION_LOCK=exclusive` unless you understand the risk of duplicate session use. Shared mode permits concurrent access outside pools. Locks do not coordinate across machines or other Telegram clients.

## Transport and limits

- `--transport http` serves stateless Streamable HTTP at `/mcp`. `--transport sse` serves legacy SSE at `/sse`. Defaults are `MCP_HOST=127.0.0.1` and `MCP_PORT=8765`, overridden by `--host` and `--port`.
- Set `TELEGRAM_MCP_HTTP_TOKEN` for bearer authentication. It is required for non-loopback binds. Keep the listener local or use a trusted TLS reverse proxy. Plain HTTP exposes the bearer token on the network. Host and Origin default to loopback. Override with comma-separated exact `MCP_ALLOWED_HOSTS` (including port) and `MCP_ALLOWED_ORIGINS` (including scheme).
- `TELEGRAM_EXPOSED_TOOLS` defaults to `all`. Examples include `read-only`, `none+get_me` and `all-list_accounts`. Unknown tool names fail startup. Write operations in future phases will require a label when multiple accounts are active.
- `TELEGRAM_TOOL_TIMEOUT_SECONDS` defaults to 55, with zero disabling the deadline. `TELEGRAM_FLOOD_SLEEP_THRESHOLD` defaults to 60 seconds. A shorter tool timeout may cancel a flood wait.
- Set `TELEGRAM_PROXY_TYPE` to socks5, socks4, http (CONNECT) or mtproxy together with `TELEGRAM_PROXY_HOST` and `TELEGRAM_PROXY_PORT`. Optional settings use the same prefix with USERNAME, PASSWORD, RDNS or SECRET. MTProxy requires SECRET. Account suffixes override global settings.

## Policy groundwork

These settings are validated at startup for later chat and file tools. They do not filter the two account tools.

- `TELEGRAM_ALLOWED_CHAT_IDS` accepts comma-separated marked IDs and @usernames with optional :topic. `TELEGRAM_BLOCKED_CHAT_IDS` blocks reads and flags write replies for redaction. `TELEGRAM_READ_STATUS_CHAT_IDS` accepts numeric marked IDs.
- Set server roots through positional directories or `TELEGRAM_ALLOWED_ROOTS`. Client roots can narrow server roots. Empty or unavailable client roots deny access unless `TELEGRAM_ALLOW_SERVER_ROOTS_FALLBACK=1`. `TELEGRAM_SERVER_ROOTS_ONLY=1` skips client discovery. `TELEGRAM_ROOTS_TIMEOUT_SECONDS` defaults to 5.
- `TELEGRAM_FILE_EXTENSIONS` uses `tool:.pdf,.txt;other:.jpg`. `TELEGRAM_DOWNLOAD_SUBDIR` defaults to downloads. Never put the configuration directory inside an allowed transfer root.

## Checks

Run `go test ./...` and `go vet ./...`. Tests exercise stdio, HTTP and SSE using fake profiles and require no Telegram credentials. CI builds Linux amd64, macOS arm64 and Windows amd64. See LICENSE and NOTICE for Apache-2.0 attribution.
