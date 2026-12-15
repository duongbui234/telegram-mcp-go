# Glossary

Terms used in the code, the ADRs and reviews. Code names are in backticks.

**Account** (`account`): one signed-in Telegram user, identified by a label such as `default` or `work`. Every tool call runs against one account, or against each account in turn for read tools when no `account` argument is given.

**Tool spec** (`tool`, built with `spec(...)` in `internal/app`): everything the server knows about one MCP tool. That covers its name, description, arguments, which argument names the chat, how it uses that chat (its access), its limits and its handler. Cross-cutting code reads the spec. It never compares tool names.

**Handler**: the function a tool spec runs once the arguments are valid and the chat is open. Related tools may share a handler that branches on the tool name for small variants.

**Exposure** (`TELEGRAM_EXPOSED_TOOLS`): which tools the server lists. Write it as `all`, `read-only` or `none`, then `+name,...` and `-name,...`.

**Gate** (`internal/gate`): the single seam between handlers and Telegram chats. It turns a target (marked ID, `@username`, alias, `me`) into a peer and admits it under the chat policy. Handlers ask the gate whether they may open or show a chat, and never read the policy lists themselves.

**Access** (`gate.Access`): how a tool uses its chat.
- **Read** is the default for read tools.
- **Write** is the default for the others.
- **Status** is for read receipts, which also require the read-status list.
- **Forum** means a forum may be opened when only some of its topics are allowed, and each message or topic is then filtered.

**Chat policy** (`gate.Policy`): the allowlist (`TELEGRAM_ALLOWED_CHAT_IDS`), the blocklist (`TELEGRAM_BLOCKED_CHAT_IDS`) and the read-status list (`TELEGRAM_READ_STATUS_CHAT_IDS`). Entries may name a forum topic as `chat:topic`.

**Omitted response**: a write to a blocklisted chat still runs, but the caller only sees "Action response omitted because the chat is blocklisted." A read of a blocklisted chat is denied.

**Alias**: a private name for a marked ID, saved per account in the aliases file and resolved by the gate.

**Root**: a directory file tools may use, from the command line or `TELEGRAM_ALLOWED_ROOTS`. A root never contains the private configuration directory.

**Scope** (`files.Scope`): the roots one tool call may use. These are the client's MCP roots narrowed to the configured roots, or the configured roots themselves with `TELEGRAM_SERVER_ROOTS_ONLY`.

**Grant**: a short-lived, owner-only JSON file named by `TELEGRAM_LOCAL_STREAM_GRANT`. It authorises one local media stream or one local document send.

**Transfer ticket** (`transfers`): a one-time HTTP URL for uploading or streaming media, served next to `/mcp` on Streamable HTTP only.

**Local request**: an HTTP request from the same machine, marked with the `X-Telegram-Mcp-Local` header. Local-only tools refuse anything else.

**Event log** / **incoming feed**: the in-memory record of new messages used by the `wait_for_*` tools, plus the optional JSONL feed file. Both exist only when an event tool is exposed.

**Session** (`config.Session`): where an account's Telegram authorisation lives, either a file in the sessions directory or a session string. A *pool* is several strings for one label; each process takes a free one.

**Config** (`config.Config`): every setting, read once from `.env` and the environment. It is the only place environment variables are read.
