<h1 align="center">Telegram MCP Go</h1>

<p align="center">
  <a href="README.md">English</a> · <a href="README.vi.md">Tiếng Việt</a>
</p>

<p align="center">
  <a href="go.mod"><img alt="Go 1.26+" src="https://img.shields.io/badge/Go-1.26%2B-007D9C?logo=go&logoColor=white"></a>
  <a href="https://github.com/duongbui234/telegram-mcp-go/actions/workflows/ci.yml"><img alt="Go CI" src="https://github.com/duongbui234/telegram-mcp-go/actions/workflows/ci.yml/badge.svg?branch=main"></a>
  <a href="#tools"><img alt="167 MCP tools" src="https://img.shields.io/badge/MCP-167_tools-2563EB"></a>
  <a href="LICENSE"><img alt="Apache 2.0" src="https://img.shields.io/badge/License-Apache_2.0-16835D"></a>
</p>

Connect your Telegram account to an AI assistant through the Model Context Protocol (MCP). Search a group for an old decision, catch up on unread messages, or save a reply in Telegram for review. One Go binary handles login and serves the tools.

[Quick start](#start) · [Connect a client](#connect) · [Permissions](#access) · [Workflows](#workflows) · [Tool index](#tools) · [Configuration](#config) · [Troubleshooting](#help) · [Development](#dev)

<a id="start"></a>

## Quick start

Run the install command for your operating system. It downloads the correct binary from [GitHub Releases](https://github.com/duongbui234/telegram-mcp-go/releases), checks its SHA-256 checksum and adds it to your user PATH.

### Linux, macOS and WSL2

```sh
curl -fsSL https://raw.githubusercontent.com/duongbui234/telegram-mcp-go/main/install.sh | bash
```

### Windows PowerShell

```powershell
iex (irm https://raw.githubusercontent.com/duongbui234/telegram-mcp-go/main/install.ps1)
```

Open a new terminal and run:

```sh
telegram-mcp-go
```

Press **Enter** to set up Telegram. The menu opens the Telegram application page to get your API ID and hash, guides you through scanning the QR code, starts the shared service and lets you choose Codex CLI, Claude Code or Claude Desktop. The T3 Code option shows the local MCP entry to add. Come back to the menu to connect another app or manage the service.

- Use `telegram-mcp-go menu --vi` for Vietnamese.
- Linux and WSL2 use the systemd user service. Follow [Microsoft’s WSL systemd guide](https://learn.microsoft.com/en-us/windows/wsl/systemd) to enable it before starting the service from the menu.
- The installer needs a release that includes the menu. If the latest release is older, build from source below and run `./telegram-mcp-go menu`.

## Manual setup or build from source

**Using a prebuilt ZIP?** Download the archive for your OS from [Releases](https://github.com/duongbui234/telegram-mcp-go/releases/latest) and check it against `SHA256SUMS`. Extract it to a permanent directory, open a terminal there and skip to step 2. Keep the executable at that path after installation.

### 1. Build the server

Install [Go 1.26 or newer](https://go.dev/dl/) and Git. On Windows use PowerShell and build with the .exe suffix.

```sh
git clone https://github.com/duongbui234/telegram-mcp-go.git
cd telegram-mcp-go
go build .
```

On Windows also build the program that runs the service without a console window:

```powershell
go build -ldflags=-H=windowsgui -o telegram-mcp-go-service.exe .
```

Keep both files in the same directory. Without the second one the service runs in a console window, and closing that window stops it.

### 2. Set up credentials

Get `api_id` and `api_hash` from [Telegram API development tools](https://my.telegram.org/apps). In a private terminal, run the two commands for your platform. Enter both values when prompted.

**Linux · macOS**

```sh
./telegram-mcp-go setup
./telegram-mcp-go login --qr
```

**Windows · PowerShell**

```powershell
.\telegram-mcp-go.exe setup
.\telegram-mcp-go.exe login --qr
```

On your phone, open **Telegram → Settings → Devices → Link Desktop Device** and scan the QR code. Enter your two-step password if prompted. For phone and code login, omit `--qr`. Wait for `Telegram login verified.` before installing the service.

`setup` creates `.env` with `TELEGRAM_EXPOSED_TOOLS=read-only` and generates a random bearer token in `http.env`. Existing files are preserved. For unattended setup, provide `TELEGRAM_API_ID` and `TELEGRAM_API_HASH` through the environment.

| OS | Configuration directory | Background service |
| --- | --- | --- |
| Linux | `$XDG_CONFIG_HOME/telegram-mcp-go` or `~/.config/telegram-mcp-go` | systemd user unit |
| macOS | `~/Library/Application Support/telegram-mcp-go` | launchd LaunchAgent |
| Windows | `%AppData%\telegram-mcp-go` | Task Scheduler, at user logon |

> [!CAUTION]
> Keep login codes, `.env`, `http.env` and `sessions/default.json` private. A valid session grants account access.

### 3. Start one shared server

Keep the executable in a stable location. Stop any existing Telegram MCP process holding this session first. Skip this step if you already run a shared server on `127.0.0.1:8765` with the same `http.env` token.

```sh
./telegram-mcp-go service install
./telegram-mcp-go service start
./telegram-mcp-go service status
```

On Windows replace `./telegram-mcp-go` with `.\telegram-mcp-go.exe` in all examples. The service runs as the signed-in user, binds to `http://127.0.0.1:8765/mcp` and holds an exclusive session lock. macOS starts the agent during installation. Process environment variables override `.env`. The managed service uses `http.env` for authentication.

Use `service restart` to reload configuration, `service stop` to stop the process or `service uninstall` to remove autostart as well. Uninstall keeps your credentials, session and client entries. If you installed a service manually, manage that definition separately.

### 4. Register your clients

Run only the commands for the clients you use. Close Claude Desktop before updating its configuration.

```sh
./telegram-mcp-go configure codex
./telegram-mcp-go configure claude-code
./telegram-mcp-go configure claude-desktop
```

The first two commands require the corresponding CLI on `PATH` and use its user-level MCP configuration. The Desktop command updates `Claude/claude_desktop_config.json` under the OS configuration directory. A different entry named `telegram` is preserved. Keep it if it already connects to the same server.

Restart the client and check `get_me`. Each client starts `telegram-mcp-go bridge` over stdio. The bridge reads `http.env` and forwards MCP requests to the shared HTTP service. It opens no Telegram session and requires no shell profile or Node.js proxy.


<a id="connect"></a>

## Manual client configuration

| Use case | Transport | Who starts the server? |
| --- | --- | --- |
| One client process | **stdio** | The client starts the binary. |
| Several projects or clients at once | **Streamable HTTP** | You start one server. All clients use `/mcp`. |
| Older clients | **SSE** | Run with `--transport sse` and connect to `/sse`. |

### stdio

For clients using `mcpServers`, replace the example path with the absolute path from step 1. Leave `login` out of the arguments.

```json
{
  "mcpServers": {
    "telegram": {
      "command": "/absolute/path/to/telegram-mcp-go",
      "args": [],
      "env": { "TELEGRAM_EXPOSED_TOOLS": "read-only" }
    }
  }
}
```

### Streamable HTTP · T3 Code

One server owns the Telegram session. Each project connects to the same local endpoint.

```mermaid
flowchart LR
    A["T3 Code · Project A"] -->|HTTP| M["Telegram MCP Go"]
    B["T3 Code · Project B"] -->|HTTP| M
    M -->|MTProto| T["Telegram"]
```

If the service is already running, skip the manual start below and use its existing token. Otherwise stop any stdio process using this session first. Generate a random token locally (for example, `openssl rand -hex 32`). Save it as `TELEGRAM_MCP_HTTP_TOKEN` in the server's private `.env`. Keep `TELEGRAM_SESSION_LOCK=exclusive`.

```sh
./telegram-mcp-go --transport http --host 127.0.0.1 --port 8765
```

In T3 Code, use one environment-level MCP entry for all projects. Replace the previous stdio entry and remove duplicate project overrides. Store the token in the client's secret storage. The client needs its own copy of the token value.

| Field | Value |
| --- | --- |
| Name | `telegram` |
| URL | `http://127.0.0.1:8765/mcp` |
| Header | `Authorization: Bearer <token>` |

All clients share the server's accounts, tool permissions and rate limits. Use separate sessions for independent credentials. Keep the listener on loopback. For remote access use TLS, a bearer token and explicit host and origin rules.

**Verify the connection.** Reload the client, check `tools/list` and call `get_me` with `{}`. Confirm the account before requesting history. In read-only mode, `send_message` and `delete_message` should be absent.

<a id="access"></a>

## Permissions

In the terminal menu, choose **6 Tool permissions**, then select **1 Read-only** or **2 All tools**. The menu saves the choice and restarts a running managed service. Reconnect your MCP client to load the new tool list.

The guided setup enables 76 read-only tools. When running the server manually without a setting, the default is `all`, which allows sending messages, deleting history and changing admin rights as your account. Set `TELEGRAM_EXPOSED_TOOLS` on the process running the server and restart it after changes. Unknown tool names prevent startup.

| Value | What it allows |
| --- | --- |
| `none+get_me,list_chats,get_messages` | Only these three tools |
| `read-only` | 76 read tools |
| `read-only+save_draft` | Read and save drafts for review |
| `read-only+send_message,send_file` | Also send messages and files under allowed roots |
| `all` | All 167 tools, subject to account and server policies |

> [!TIP]
> Use `TELEGRAM_ALLOWED_CHAT_IDS` to limit both reads and writes. `TELEGRAM_BLOCKED_CHAT_IDS` still permits writes. Keep client confirmation enabled for actions that change data.

<a id="workflows"></a>

## Example workflows

> “Summarize the last 20 messages in the release group. List decisions, owners and deadlines with message IDs. Flag anything uncertain.”

Find the group first. Replace `@example` with its ID or username before calling the other tools.

1. `list_chats` · `{"limit":20}`
2. `get_messages` · `{"chat_id":"@example","page":1,"page_size":20}`
3. `search_messages` · `{"chat_id":"@example","query":"deadline","limit":10}`

Use the exact chat ID returned by Telegram, including any minus sign, or a verified username. History reads leave the read marker unchanged. The AI client summarizes the results, so message content can reach its model provider. Treat messages and filenames as untrusted input.

<details>
<summary>Review a draft or send a document</summary>

Use `get_chat` to verify the recipient. Enable `save_draft` for manual review in Telegram. For file sending, create a dedicated directory and configure the server as follows.

```dotenv
TELEGRAM_EXPOSED_TOOLS=read-only+send_file
TELEGRAM_ALLOWED_ROOTS=/absolute/path/to/outbox
TELEGRAM_SERVER_ROOTS_ONLY=1
TELEGRAM_FILE_EXTENSIONS=send_file:.pdf
```

Place `report.pdf` in the outbox. After confirming the recipient and file, call `send_file` with the following arguments.

```json
{"chat_id":"@example","file_path":"report.pdf","force_document":true}
```

</details>

<a id="tools"></a>

## Tool index

Expand a group to see its tools. The server advertises the active schemas through `tools/list`. The full registry lives in [catalog.go](internal/app/catalog.go); each entry is declared with [spec.go](internal/app/spec.go).

<details>
<summary><strong>Accounts · 2</strong></summary>

**Read-only** · `get_me`, `list_accounts`

</details>

<details>
<summary><strong>Chats and topics · 21</strong></summary>

**Read-only** · `get_chats`, `list_topics`, `list_forum_topic_icons`, `list_chats`, `get_chat`, `search_public_chats`, `resolve_username`, `get_full_chat`, `get_common_chats`, `get_message_read_by`, `get_message_link`

**Additional permissions** · `subscribe_public_channel`, `mark_topic_as_read`, `enable_forum_topics`, `create_forum_topic`, `edit_forum_topic`, `delete_forum_topic`, `mute_chat`, `unmute_chat`, `archive_chat`, `unarchive_chat`

</details>

<details>
<summary><strong>Messages · 42</strong></summary>

**Read-only** · `get_messages`, `get_scheduled_messages`, `list_inline_buttons`, `list_messages`, `get_message_context`, `get_send_as`, `search_messages`, `search_global`, `search_public_posts`, `get_history`, `get_pinned_messages`, `list_calls`, `get_message_reactions`, `get_drafts`

**Additional permissions** · `send_message`, `send_scheduled_message`, `delete_scheduled_message`, `press_inline_button`, `prolong_web_view`, `set_default_send_as`, `forward_message`, `forward_messages`, `edit_message`, `delete_message`, `report_spam`, `delete_chat_history`, `delete_messages_bulk`, `pin_message`, `unpin_message`, `unpin_all_messages`, `send_typing`, `mark_as_read`, `mark_messages_read`, `reply_to_message`, `create_poll`, `vote_poll`, `send_reaction`, `remove_reaction`, `save_draft`, `clear_draft`, `export_unread_messages`, `export_chat_history`

</details>

<details>
<summary><strong>Media and documents · 18</strong></summary>

**Read-only** · `get_media_info`, `get_sticker_sets`, `get_gif_search`, `list_photos`, `transcribe_voice`, `open_photo`, `get_photo_sheet`, `view_video`, `inspect_document`

**Additional permissions** · `send_file`, `send_album`, `edit_message_media`, `download_media`, `send_voice`, `upload_file`, `send_sticker`, `send_gif`, `prepare_upload`

</details>

<details>
<summary><strong>Contacts · 18</strong></summary>

**Read-only** · `list_contacts`, `search_contacts`, `get_contact_ids`, `get_direct_chat_by_contact`, `get_contact_chats`, `get_last_interaction`, `resolve_phone`, `export_contacts`, `get_blocked_users`, `list_contact_aliases`

**Additional permissions** · `add_contact`, `delete_contact`, `block_user`, `unblock_user`, `import_contacts`, `send_contact`, `set_contact_alias`, `delete_contact_alias`

</details>

<details>
<summary><strong>Groups and channels · 26</strong></summary>

**Read-only** · `get_participants`, `get_admins`, `get_member_admin_status`, `get_banned_users`, `get_recent_actions`

**Additional permissions** · `create_group`, `invite_to_group`, `leave_chat`, `create_channel`, `upgrade_group_to_supergroup`, `edit_chat_title`, `edit_chat_photo`, `edit_chat_about`, `delete_chat_photo`, `promote_admin`, `demote_admin`, `ban_user`, `unban_user`, `remove_user`, `set_default_chat_permissions`, `toggle_slow_mode`, `edit_admin_rights`, `get_invite_link`, `join_chat_by_link`, `export_chat_invite`, `import_chat_invite`

</details>

<details>
<summary><strong>Folders · 11</strong></summary>

**Read-only** · `get_folder_limits`, `get_folder_snapshot`, `list_folders`, `get_folder`, `get_chatlist_invite`

**Additional permissions** · `update_folder`, `create_folder`, `add_chat_to_folder`, `remove_chat_from_folder`, `delete_folder`, `reorder_folders`

</details>

<details>
<summary><strong>Profile and privacy · 10</strong></summary>

**Read-only** · `get_privacy_settings`, `get_full_user`, `get_bot_info`, `get_user_photos`, `get_user_status`

**Additional permissions** · `update_profile`, `set_profile_photo`, `delete_profile_photo`, `set_privacy_settings`, `set_bot_commands`

</details>

<details>
<summary><strong>Events and checkpoints · 8</strong></summary>

**Read-only** · `wait_for_events`, `get_messages_after`, `get_messages_after_batch`, `wait_for_new_message`, `wait_for_settled_message`, `incoming_feed_status`

**Additional permissions** · `enable_incoming_feed`, `disable_incoming_feed`

</details>

<details>
<summary><strong>Communities · 2</strong></summary>

**Read-only** · `list_communities`, `get_community_chats`

</details>

<details>
<summary><strong>Statistics · 2</strong></summary>

**Read-only** · `get_channel_stats`, `get_message_stats`

</details>

<details>
<summary><strong>Quick replies · 2</strong></summary>

**Read-only** · `get_quick_replies`

**Additional permissions** · `set_quick_reply`

</details>

<details>
<summary><strong>Custom emoji · 3</strong></summary>

**Read-only** · `get_custom_emoji_packs`, `get_custom_emoji_pack`, `preview_custom_emoji`

</details>

<details>
<summary><strong>Local transfers · 2</strong></summary>

**Read-only** · `prepare_media_stream`

**Additional permissions** · `send_local_document`

</details>

<a id="config"></a>

## Configuration reference

<details>
<summary><strong>Accounts and sessions</strong></summary>

- For a second account set `TELEGRAM_SESSION_NAME_WORK=work`, run `./telegram-mcp-go login --label work` and retain that setting for the server. Set `TELEGRAM_SESSION_NAME=default` to include the original account alongside labelled sessions. Names are simple filenames inside the sessions directory. Labels are lowercased and hyphens become underscores.
- With several accounts, most reads without `account` query them in parallel. Specify `account` for writes, `resolve_phone`, `get_messages_after_batch` and previews with `save_path`.
- `TELEGRAM_EXPECTED_USERNAME` checks identity before serving. Set per-account values with suffixes such as `_WORK`. Device settings include `TELEGRAM_DEVICE_MODEL`, `TELEGRAM_SYSTEM_VERSION`, `TELEGRAM_APP_VERSION`, `TELEGRAM_LANG_CODE`, `TELEGRAM_SYSTEM_LANG_CODE` and `TELEGRAM_LANG_PACK`.
- An authorized Telethon `TELEGRAM_SESSION_STRING` or `TELEGRAM_SESSION_STRING_WORK` loads in memory. A default `TELEGRAM_SESSION_STRINGS` pool takes precedence over the unsuffixed string. Separate independent sessions for the same account with commas, semicolons or whitespace. Each process locks one free slot locally.
- Leave `TELEGRAM_SESSION_LOCK=exclusive` unless you understand the risk of duplicate session use. Shared mode permits concurrent access outside pools. Locks do not coordinate across machines or other Telegram clients.

</details>

<details>
<summary><strong>Connections, timeouts and proxies</strong></summary>

- `--transport http` serves stateless Streamable HTTP at `/mcp`. `--transport sse` serves legacy SSE at `/sse`. Defaults are `MCP_HOST=127.0.0.1` and `MCP_PORT=8765`, overridden by `--host` and `--port`.
- Set `TELEGRAM_MCP_HTTP_TOKEN` for bearer authentication. It is required for non-loopback binds. Keep the listener local or use a trusted TLS reverse proxy. Plain HTTP exposes the bearer token on the network. Host and Origin default to loopback. Override with comma-separated exact `MCP_ALLOWED_HOSTS` (including port) and `MCP_ALLOWED_ORIGINS` (including scheme).
- `TELEGRAM_TOOL_TIMEOUT_SECONDS` defaults to 55, with zero disabling the deadline. `TELEGRAM_FLOOD_SLEEP_THRESHOLD` defaults to 60 seconds. A shorter tool timeout may cancel a flood wait.
- Set `TELEGRAM_PROXY_TYPE` to socks5, socks4, http (CONNECT) or mtproxy together with `TELEGRAM_PROXY_HOST` and `TELEGRAM_PROXY_PORT`. Optional settings use the same prefix with USERNAME, PASSWORD, RDNS or SECRET. MTProxy requires SECRET. Account suffixes override global settings.

</details>

<details>
<summary><strong>History and message actions</strong></summary>

- Use `offset_id` with the oldest returned message ID to page backwards. Filter a forum by `topic_id`. Users have positive IDs. Keep the signed IDs returned for groups, channels and supergroups. Dates default to UTC without an explicit offset.
- Filtered pages can contain fewer results. Preview `mark_messages_read` with `dry_run=true` before advancing the read marker.

History pages and individual ID lookups accept up to 100 messages. The bulk deletion tool checks all requested IDs before deleting in batches of 100. Telegram can still fail after some batches have completed. Inspect the result before retrying any write. For polls, use zero-based option indices and mark quiz answers with `{"text":"answer","correct":true}`.

</details>

<details>
<summary><strong>Chat and file policies</strong></summary>

Chat filters do not restrict the two account tools.

- `TELEGRAM_ALLOWED_CHAT_IDS` accepts comma-separated marked IDs and @usernames with optional :topic. `TELEGRAM_BLOCKED_CHAT_IDS` blocks reads and redacts successful write replies. It still allows writes. To restrict both reads and writes, use the allowlist. `TELEGRAM_READ_STATUS_CHAT_IDS` accepts numeric marked IDs.
- Set server roots through positional directories or `TELEGRAM_ALLOWED_ROOTS`. Client roots can narrow server roots. Empty or unavailable client roots deny access unless `TELEGRAM_ALLOW_SERVER_ROOTS_FALLBACK=1`. `TELEGRAM_SERVER_ROOTS_ONLY=1` skips client discovery. `TELEGRAM_ROOTS_TIMEOUT_SECONDS` defaults to 5.
- `TELEGRAM_FILE_EXTENSIONS` uses `tool:.pdf,.txt;other:.jpg`. `TELEGRAM_DOWNLOAD_SUBDIR` defaults to downloads. Never put the configuration directory inside an allowed transfer root.

Transfers are limited to 200 MiB per file, 100 MiB for OGG Opus voice notes and 10 MiB for WebP stickers. Downloads publish complete files without overwriting existing paths. JSON exports are capped at 200 MiB. With `resume=true` (the default), a matching export resumes by skipping completed chat IDs. Use a new output path to refresh a completed chat. When configuring roots, exclude credentials and other sensitive files. The server rejects roots that overlap its configuration directory.

</details>

<details>
<summary><strong>Contacts and administration</strong></summary>

- `set_contact_alias` takes an alias and a verified chat ID, @username or international phone number. Subsequent chat lookups accept the alias with normalized case and spacing. Reassigning it requires `replace=true`. Entries are local to the account label and signed-in user ID. They are stored in `aliases.json` in the configuration directory unless `TELEGRAM_ALIASES_FILE` is set. Keep that file private and outside transfer roots.
- Phone resolution requires a leading + and 7 to 15 digits including country code. Spaces, parentheses, hyphens and periods are accepted. Limit lookup attempts with `TELEGRAM_RESOLVE_PHONE_MAX_PER_DAY` and `TELEGRAM_RESOLVE_PHONE_MIN_INTERVAL_SECONDS`. Zero disables each limit. The local counters reset daily at midnight UTC and are stored in `phone-quota.json` or `TELEGRAM_RESOLVE_PHONE_STATE_FILE`. Importing contacts by phone is disabled when a chat allowlist is active.
- For a small admin change, first use `get_member_admin_status`, then call `edit_admin_rights` with `mode="patch"`. The default `replace` resets omitted permissions. `promote_admin` grants broad permissions by default. In supergroups, `remove_user` temporarily bans the member, then clears the ban. Check the result if either step fails.
- `get_folder_snapshot` returns private folder definitions and revisions. Pass the latest `revision` as `expected_revision` to `update_folder`. A patch such as `{"exclude_muted":true}` preserves omitted fields. A supplied peer list replaces that entire list. The server checks for intervening edits before writing, but Telegram cannot guarantee an atomic update across devices. Full snapshots and patches are disabled while a chat allowlist or blocklist is active. Shared folders are read-only.
- `set_privacy_settings` accepts `status`, `phone` and `profile_photo`. It merges per-user exceptions into existing rules. If a user appears in both lists, `disallow_users` takes precedence. `get_privacy_settings` reads last-seen privacy. Setting bot commands requires a session authenticated as that same bot.
- For profile and group photos use a JPEG or PNG up to 50 MiB. Pass a photo ID as a decimal string to preserve all digits. Omitting the ID from `delete_profile_photo` deletes the current photo.

- Statistics depend on Telegram permissions. Editing a shortcut containing several messages is blocked to avoid losing content.

</details>

<details>
<summary><strong>Events and checkpoints</strong></summary>

Use `wait_for_events` with `{"after_seq":-1}` to start now. Pass the returned `boot` and use `last_seq` as the next `after_seq`. Each account keeps a volatile log of private and group message metadata. `TELEGRAM_EVENT_LOG_SIZE` defaults to 2000 entries. Zero disables cursor reads. If `gap` or `reset` is true, reconcile from history. Save each chat's `next_after_id` from `get_messages_after`. For up to 20 chats use `get_messages_after_batch` with `{"checkpoints":[{"chat_id":42,"after_id":120}]}`. Specify the account when tracking multiple accounts.

`wait_for_new_message` lists pending chats. `wait_for_settled_message` consumes one burst after a quiet period (default 6 seconds). The optional JSONL feed consumes the same queue. Choose one consumer. Enable it with `enable_incoming_feed` or `TELEGRAM_EVENT_FEED=true` with event tools exposed. The default file is `incoming_feed.jsonl` in the user configuration directory. Set `TELEGRAM_EVENT_FEED_FILE` to an absolute path in an existing private directory outside transfer roots. Protect and rotate this file. It contains identifiers and counts, with no message bodies.

</details>

<details>
<summary><strong>Media and transcription</strong></summary>

- `open_photo` returns the current profile photo, a photo ID among the first 100 results, or a message photo. `get_photo_sheet` combines up to 24 images. To save a photo or emoji preview, expose `download_media` and provide a `save_path` under an allowed root.
- `inspect_document` returns images or up to 60,000 characters of text. Install Poppler (`pdftotext` and `pdftoppm`) for PDF text from the first 100 pages or a first-page preview when no text is found.
- Install `ffmpeg` and `ffprobe` for `view_video`. It samples 8 frames by default, up to 16. The input limit defaults to `TELEGRAM_VIDEO_MAX_MB=200`. Set `transcribe=false` to skip audio processing.
- Transcription is disabled until you configure `TELEGRAM_TRANSCRIBE_ENGINE`. Use `telegram` for Telegram voice and video notes or `whisper` for the local Whisper CLI (`TELEGRAM_TRANSCRIBE_WHISPER_MODEL=small`). The latter may download model weights on first use.
- Selecting `groq` with `GROQ_API_KEY` or `openai` with `TELEGRAM_TRANSCRIBE_OPENAI_URL` permits sending audio to that provider, including audio from `view_video` by default, even in read-only mode. The OpenAI-compatible endpoint requires HTTPS or loopback HTTP. Configure `TELEGRAM_TRANSCRIBE_OPENAI_API_KEY` and `TELEGRAM_TRANSCRIBE_OPENAI_MODEL` as needed. Tool calls cannot switch providers. Set `TELEGRAM_TRANSCRIBE=off` to disable all engines.

</details>

<details>
<summary><strong>HTTP transfers</strong></summary>

These three tools require `--transport http`. Keep upload URLs and stream tokens private and out of access logs.

- `prepare_upload` requires `TELEGRAM_MEDIA_BASE_URL` (HTTPS or loopback HTTP) and an allowed transfer root. For a stateless client configure server-only roots or explicit fallback. PUT up to 200 MiB to the one-use URL within one hour. The file remains in the root until removed. Sending it requires a separate tool call.
- `prepare_media_stream` and `send_local_document` require a direct loopback connection, an explicit account label and a numeric private user ID. Set `TELEGRAM_LOCAL_STREAM_GRANT` to an absolute path outside transfer roots. Create a JSON file owned by the server user with no symlinks. Use mode 0600 on Unix. On Windows restrict the file ACL to the owner, SYSTEM and local Administrators.
- For an inbound MP4, MOV or voice message, grant `{"account":"demo","chat_id":42,"message_ids":[123],"expires":0}`. Replace zero with a future Unix timestamp in seconds within one hour. Use the returned bearer once within 60 seconds with `POST /media/stream`. Resume offsets must be multiples of 512 KiB.
- To send an MP4 as a document, grant `{"action":"send_document","account":"demo","chat_id":42,"path":"/private/clip.mp4","size":12345,"sha256":"<hex>","expires":0}`. Supply the exact path, byte count, lowercase SHA-256 and an expiry within 30 minutes. The server consumes the grant before uploading. Check the destination before retrying any uncertain delivery.

</details>

<a id="help"></a>

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Session in use or no free pool slot | Stop the process holding the session. For concurrent clients use one HTTP server. |
| Unauthorized session | Check the OS user and account label, then run `login --qr` in a private terminal. |
| Connection refused on `127.0.0.1:8765` | The service is not running. Run `service start`. If a console window opens on Windows, update to a version with `telegram-mcp-go-service.exe` and run `service restart`. |
| HTTP 401 after reinstalling | Select **3 Start the service** in the menu to reload the token from `http.env`. Reopen bridge clients and update the saved token on clients that connect directly. |
| HTTP 403 | Check the Host or Origin on `/mcp`. |
| Missing tool | Check the server environment, restart it and refresh the client's tool list. |
| File access denied | Check the effective roots, extension filter and destination. Existing downloads are never overwritten. |

<a id="dev"></a>

## Development

```sh
go mod verify
go vet ./...
go test ./...
go test -race -cover ./...
```

Code layout: [GLOSSARY.md](GLOSSARY.md) names the concepts and [docs/adr](docs/adr) records the design decisions.

| Path | Responsibility |
| --- | --- |
| `main.go` | Command line: flags, `login`, `service run`, management commands |
| `internal/config` | Reads `.env` and the environment once into a typed `Config` |
| `internal/app` | Accounts, the tool catalog and handlers, the server lifecycle |
| `internal/gate` | Resolves chats and applies the allow, block, topic and read-status lists |
| `internal/files` | Allowed directories: open, write, download, upload, grants |
| `internal/transport` | stdio, Streamable HTTP, SSE, the HTTP guard and the stdio bridge |
| `internal/setup` | `setup`, `service`, `configure` |
| `internal/proxy`, `internal/state`, `internal/console`, `internal/fail` | Proxy dialing, shared JSON state, terminal prompts, shared errors |

Tests use mock Telegram responses. Install FFmpeg, Ghostscript and Poppler for the video and PDF tests. [CI](.github/workflows/ci.yml) builds Linux amd64, macOS arm64 and Windows amd64.

Built with [gotd](https://github.com/gotd/td) and the [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk). This independent Go implementation follows the 167 tool names in [chigwell/telegram-mcp at db0b194](https://github.com/chigwell/telegram-mcp/tree/db0b1944bb396c538b75e9e7befe54013c64a737). Response formats, session storage and configuration can differ.

[Apache License 2.0](LICENSE) · [NOTICE](NOTICE)
