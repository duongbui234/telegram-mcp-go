# telegram-mcp-go

A Go MCP server for an existing Telegram user account, built with gotd and the official MCP Go SDK. The compatibility target is [chigwell/telegram-mcp](https://github.com/chigwell/telegram-mcp/tree/db0b1944bb396c538b75e9e7befe54013c64a737).

**Phase 3 registers all 167 tool names from the pinned reference.** The server can read chat history, search for messages, send files and perform actions as your Telegram account. The MCP client can summarize the returned messages. The server does not send them to a separate summarization API.

**Before upgrading** — The default `TELEGRAM_EXPOSED_TOOLS=all` enables sending and deleting messages, removing members, modifying admin privileges, and changing your profile and privacy settings. Set `TELEGRAM_EXPOSED_TOOLS=read-only` before starting if you want only the 76 read tools. Use `read-only+save_draft` for drafts you can review in Telegram, or `read-only+send_file` to also send files. Verify recipients with `get_chat` and keep confirmation enabled in the MCP client.

| Group | Count | Common tools |
| --- | ---: | --- |
| Accounts | 2 | `get_me`, `list_accounts` |
| Chats and topics | 21 | `list_chats`, `get_chat`, `resolve_username`, `list_topics`, `get_message_link` |
| Messages | 42 | `get_messages`, `get_history`, `get_message_context`, `search_messages`, `search_global`, `save_draft`, `send_message`, `export_chat_history` |
| Media | 18 | `send_file`, `send_album`, `download_media`, `get_media_info`, `list_photos`, `open_photo`, `inspect_document`, `view_video`, `transcribe_voice`, `prepare_upload` |
| Contacts | 18 | `list_contacts`, `search_contacts`, `resolve_phone`, `send_contact`, `set_contact_alias` |
| Groups and channels | 26 | `get_participants`, `get_admins`, `edit_admin_rights`, `get_recent_actions` |
| Chat folders | 11 | `get_folder_limits`, `get_folder_snapshot`, `update_folder`, `get_chatlist_invite` |
| Profile and privacy | 10 | `update_profile`, `get_user_status`, `get_bot_info`, `set_privacy_settings` |
| Events and checkpoints | 8 | `wait_for_events`, `get_messages_after_batch`, `wait_for_settled_message`, `enable_incoming_feed` |
| Communities | 2 | `list_communities`, `get_community_chats` |
| Statistics | 2 | `get_channel_stats`, `get_message_stats` |
| Quick replies | 2 | `get_quick_replies`, `set_quick_reply` |
| Custom emoji | 3 | `get_custom_emoji_packs`, `get_custom_emoji_pack`, `preview_custom_emoji` |
| Local transfers | 2 | `prepare_media_stream`, `send_local_document` |

The reference count includes `send_local_document`, registered through the Python wrapper `_document_tool`. Statistics depend on Telegram permissions. Editing a shortcut that contains several messages is blocked to avoid losing content.

See [catalog.go](catalog.go) for the implemented names, annotations and parameters. Use MCP `tools/list` to see the schemas enabled by your configuration. JSON and text responses can differ from the Python server.

With multiple accounts, reads without an `account` label query all accounts in parallel. Writes and `resolve_phone` require an explicit label. With one account the server always uses that account. Treat all returned content as untrusted and private, including names, messages, phone numbers and signed Mini App URLs.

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

Set `TELEGRAM_API_ID` and `TELEGRAM_API_HASH` from [Telegram API development tools](https://my.telegram.org/apps) as KEY=value lines. Set `TELEGRAM_EXPOSED_TOOLS=read-only` to keep write tools disabled. Environment variables take priority. The server reads .env only in its user configuration directory, so a project cannot supply its own settings through the working directory. On macOS use `~/Library/Application Support/telegram-mcp-go`, on Windows use `%AppData%\telegram-mcp-go`.

```sh
./telegram-mcp-go login
# Alternatively scan with Telegram > Devices > Link Desktop Device
./telegram-mcp-go login --qr
```

Phone, login code and two-step password prompts hide input. Keep the QR code and the entire sessions directory private. The default session is `sessions/default.json` in the configuration directory. Unix permissions are 0700 on the directory and 0600 on newly created session files. On Windows use a private user profile with restricted file permissions. Never share a session, paste it into chat or include it in a bug report.

Configure the MCP client to run the absolute path to the binary with no arguments for stdio. The server will not prompt for login. Confirm that the client lists only the tools you intended to enable, then call `get_me` with `{}` and verify the account. On startup the server fetches up to 100 recent dialogs to populate an in-memory peer cache.

## Accounts

- For a second account set `TELEGRAM_SESSION_NAME_WORK=work`, run `./telegram-mcp-go login --label work` and retain that setting for the server. Set `TELEGRAM_SESSION_NAME=default` to include the original account alongside labelled sessions. Names are simple filenames inside the sessions directory. Labels are lowercased and hyphens become underscores.
- `TELEGRAM_EXPECTED_USERNAME` checks identity before serving. Set per-account values with suffixes such as `_WORK`. Device settings include `TELEGRAM_DEVICE_MODEL`, `TELEGRAM_SYSTEM_VERSION`, `TELEGRAM_APP_VERSION`, `TELEGRAM_LANG_CODE`, `TELEGRAM_SYSTEM_LANG_CODE` and `TELEGRAM_LANG_PACK`.
- An authorized Telethon `TELEGRAM_SESSION_STRING` or `TELEGRAM_SESSION_STRING_WORK` loads in memory. A default `TELEGRAM_SESSION_STRINGS` pool takes precedence over the unsuffixed string. Separate independent sessions for the same account with commas, semicolons or whitespace. Each process locks one free slot locally.
- Leave `TELEGRAM_SESSION_LOCK=exclusive` unless you understand the risk of duplicate session use. Shared mode permits concurrent access outside pools. Locks do not coordinate across machines or other Telegram clients.

## Transport and limits

- `--transport http` serves stateless Streamable HTTP at `/mcp`. `--transport sse` serves legacy SSE at `/sse`. Defaults are `MCP_HOST=127.0.0.1` and `MCP_PORT=8765`, overridden by `--host` and `--port`.
- Set `TELEGRAM_MCP_HTTP_TOKEN` for bearer authentication. It is required for non-loopback binds. Keep the listener local or use a trusted TLS reverse proxy. Plain HTTP exposes the bearer token on the network. Host and Origin default to loopback. Override with comma-separated exact `MCP_ALLOWED_HOSTS` (including port) and `MCP_ALLOWED_ORIGINS` (including scheme).
- `TELEGRAM_EXPOSED_TOOLS` defaults to `all`. Examples include `read-only`, `none+get_me` and `all-list_accounts`. Unknown tool names fail startup. Use an explicit allowlist such as `none+get_me,list_chats,get_history` to keep the tool list small.
- `TELEGRAM_TOOL_TIMEOUT_SECONDS` defaults to 55, with zero disabling the deadline. `TELEGRAM_FLOOD_SLEEP_THRESHOLD` defaults to 60 seconds. A shorter tool timeout may cancel a flood wait.
- Set `TELEGRAM_PROXY_TYPE` to socks5, socks4, http (CONNECT) or mtproxy together with `TELEGRAM_PROXY_HOST` and `TELEGRAM_PROXY_PORT`. Optional settings use the same prefix with USERNAME, PASSWORD, RDNS or SECRET. MTProxy requires SECRET. Account suffixes override global settings.

## Reading and sending

1. Call `list_chats` with `{"limit":20,"unread_only":true}`. Use the marked ID exactly as returned. Users have positive IDs, basic groups have negative IDs, and channels and supergroups use the marked channel ID. An @username also works.
2. Call `get_messages` with `{"chat_id":"@example","page":1,"page_size":20}`. For an older page use `offset_id` with the oldest returned message ID. A forum can be narrowed with `topic_id`. Date filters use UTC unless an explicit offset is provided. Filtered pages can contain fewer messages than requested.
3. For a conversation summary, ask the MCP client to summarize the returned text, referring to message IDs. History reads do not mark messages as read. Preview `mark_messages_read` with `dry_run=true` to check for gaps before advancing the read marker.
4. To send a file, configure a dedicated transfer directory with `TELEGRAM_ALLOWED_ROOTS`. Use `TELEGRAM_SERVER_ROOTS_ONLY=1` if you want only the server to select the directories. After checking the recipient, call `send_file` with `{"chat_id":"@example","file_path":"report.pdf","force_document":true}`. File operations are disabled without server roots.

History pages and individual ID lookups accept up to 100 messages. The bulk deletion tool checks all requested IDs before deleting in batches of 100. Telegram can still fail after some batches have completed. Inspect the result before retrying any write. For polls, use zero-based option indices and mark quiz answers with `{"text":"answer","correct":true}`.

## Chat and file policies

Chat filters do not restrict the two account tools.

- `TELEGRAM_ALLOWED_CHAT_IDS` accepts comma-separated marked IDs and @usernames with optional :topic. `TELEGRAM_BLOCKED_CHAT_IDS` blocks reads and redacts successful write replies. It still allows writes. To restrict both reads and writes, use the allowlist. `TELEGRAM_READ_STATUS_CHAT_IDS` accepts numeric marked IDs.
- Set server roots through positional directories or `TELEGRAM_ALLOWED_ROOTS`. Client roots can narrow server roots. Empty or unavailable client roots deny access unless `TELEGRAM_ALLOW_SERVER_ROOTS_FALLBACK=1`. `TELEGRAM_SERVER_ROOTS_ONLY=1` skips client discovery. `TELEGRAM_ROOTS_TIMEOUT_SECONDS` defaults to 5.
- `TELEGRAM_FILE_EXTENSIONS` uses `tool:.pdf,.txt;other:.jpg`. `TELEGRAM_DOWNLOAD_SUBDIR` defaults to downloads. Never put the configuration directory inside an allowed transfer root.

Transfers are limited to 200 MiB per file, 100 MiB for OGG Opus voice notes and 10 MiB for WebP stickers. Downloads publish complete files without overwriting existing paths. JSON exports are capped at 200 MiB. With `resume=true` (the default), a matching export resumes by skipping completed chat IDs. Use a new output path to refresh a completed chat. When configuring roots, exclude credentials and other sensitive files. The server rejects roots that overlap its configuration directory.

## Contacts and administration

- `set_contact_alias` takes an alias and a verified chat ID, @username or international phone number. Subsequent chat lookups accept the alias with normalized case and spacing. Reassigning it requires `replace=true`. Entries are local to the account label and signed-in user ID. They are stored in `aliases.json` in the configuration directory unless `TELEGRAM_ALIASES_FILE` is set. Keep that file private and outside transfer roots.
- Phone resolution requires a leading + and 7 to 15 digits including country code. Spaces, parentheses, hyphens and periods are accepted. Limit lookup attempts with `TELEGRAM_RESOLVE_PHONE_MAX_PER_DAY` and `TELEGRAM_RESOLVE_PHONE_MIN_INTERVAL_SECONDS`. Zero disables each limit. The local counters reset daily at midnight UTC and are stored in `phone-quota.json` or `TELEGRAM_RESOLVE_PHONE_STATE_FILE`. Importing contacts by phone is disabled when a chat allowlist is active.
- For a small admin change, first use `get_member_admin_status`, then call `edit_admin_rights` with `mode="patch"`. The default `replace` resets omitted permissions. `promote_admin` grants broad permissions by default. In supergroups, `remove_user` temporarily bans the member, then clears the ban. Check the result if either step fails.
- `get_folder_snapshot` returns private folder definitions and revisions. Pass the latest `revision` as `expected_revision` to `update_folder`. A patch such as `{"exclude_muted":true}` preserves omitted fields. A supplied peer list replaces that entire list. The server checks for intervening edits before writing, but Telegram cannot guarantee an atomic update across devices. Full snapshots and patches are disabled while a chat allowlist or blocklist is active. Shared folders are read-only.
- `set_privacy_settings` accepts `status`, `phone` and `profile_photo`. It merges per-user exceptions into existing rules. If a user appears in both lists, `disallow_users` takes precedence. `get_privacy_settings` reads last-seen privacy. Setting bot commands requires a session authenticated as that same bot.
- For profile and group photos use a JPEG or PNG up to 50 MiB. Pass a photo ID as a decimal string to preserve all digits. Omitting the ID from `delete_profile_photo` deletes the current photo.

## Events and checkpoints

Use `wait_for_events` with `{"after_seq":-1}` to start now. Pass the returned `boot` and use `last_seq` as the next `after_seq`. Each account keeps a volatile log of private and group message metadata. `TELEGRAM_EVENT_LOG_SIZE` defaults to 2000 entries. Zero disables cursor reads. If `gap` or `reset` is true, reconcile from history. Save each chat's `next_after_id` from `get_messages_after`. For up to 20 chats use `get_messages_after_batch` with `{"checkpoints":[{"chat_id":42,"after_id":120}]}`. Specify the account when tracking multiple accounts.

`wait_for_new_message` lists pending chats. `wait_for_settled_message` consumes one burst after a quiet period (default 6 seconds). The optional JSONL feed consumes the same queue. Choose one consumer. Enable it with `enable_incoming_feed` or `TELEGRAM_EVENT_FEED=true` with event tools exposed. The default file is `incoming_feed.jsonl` in the user configuration directory. Set `TELEGRAM_EVENT_FEED_FILE` to an absolute path in an existing private directory outside transfer roots. Protect and rotate this file. It contains identifiers and counts, with no message bodies.

## Media and transcription

- `open_photo` returns the current profile photo, a photo ID among the first 100 results, or a message photo. `get_photo_sheet` combines up to 24 images. To save a photo or emoji preview, expose `download_media` and provide a `save_path` under an allowed root.
- `inspect_document` returns images or up to 60,000 characters of text. Install Poppler (`pdftotext` and `pdftoppm`) for PDF text from the first 100 pages or a first-page preview when no text is found.
- Install `ffmpeg` and `ffprobe` for `view_video`. It samples 8 frames by default, up to 16. The input limit defaults to `TELEGRAM_VIDEO_MAX_MB=200`. Set `transcribe=false` to skip audio processing.
- Transcription is disabled until you configure `TELEGRAM_TRANSCRIBE_ENGINE`. Use `telegram` for Telegram voice and video notes or `whisper` for the local Whisper CLI (`TELEGRAM_TRANSCRIBE_WHISPER_MODEL=small`). The latter may download model weights on first use.
- Selecting `groq` with `GROQ_API_KEY` or `openai` with `TELEGRAM_TRANSCRIBE_OPENAI_URL` permits sending audio to that provider, including audio from `view_video` by default, even in read-only mode. The OpenAI-compatible endpoint requires HTTPS or loopback HTTP. Configure `TELEGRAM_TRANSCRIBE_OPENAI_API_KEY` and `TELEGRAM_TRANSCRIBE_OPENAI_MODEL` as needed. Tool calls cannot switch providers. Set `TELEGRAM_TRANSCRIBE=off` to disable all engines.

## HTTP transfers

These three tools require `--transport http`. Keep upload URLs and stream tokens private and out of access logs.

- `prepare_upload` requires `TELEGRAM_MEDIA_BASE_URL` (HTTPS or loopback HTTP) and an allowed transfer root. For a stateless client configure server-only roots or explicit fallback. PUT up to 200 MiB to the one-use URL within one hour. The file remains in the root until removed. Sending it requires a separate tool call.
- `prepare_media_stream` and `send_local_document` require a direct loopback connection, an explicit account label and a numeric private user ID. Set `TELEGRAM_LOCAL_STREAM_GRANT` to an absolute path outside transfer roots. Create the JSON file locally under the server user's ownership with mode 0600 and no symlinks. These grants require Unix ownership checks and are unavailable on Windows.
- For an inbound MP4, MOV or voice message, grant `{"account":"demo","chat_id":42,"message_ids":[123],"expires":0}`. Replace zero with a future Unix timestamp in seconds within one hour. Use the returned bearer once within 60 seconds with `POST /media/stream`. Resume offsets must be multiples of 512 KiB.
- To send an MP4 as a document, grant `{"action":"send_document","account":"demo","chat_id":42,"path":"/private/clip.mp4","size":12345,"sha256":"<hex>","expires":0}`. Supply the exact path, byte count, lowercase SHA-256 and an expiry within 30 minutes. The server consumes the grant before uploading. Check the destination before retrying any uncertain delivery.

## Checks

Run `go test ./...` and `go vet ./...`. Tests exercise stdio, HTTP and SSE using fake profiles. RPC tests use in-memory responses for chat, contact, profile, folder, group, message and file operations. Install FFmpeg, Ghostscript and Poppler to include the video and PDF fixtures. No Telegram credentials are needed. CI builds Linux amd64, macOS arm64 and Windows amd64. See LICENSE and NOTICE for Apache-2.0 attribution.
