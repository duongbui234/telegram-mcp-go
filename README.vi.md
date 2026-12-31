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

Kết nối tài khoản Telegram của bạn với trợ lý AI qua Model Context Protocol (MCP). Bạn có thể tìm lại một quyết định trong nhóm, tóm tắt tin chưa đọc hoặc lưu câu trả lời vào bản nháp Telegram để xem trước. Chỉ cần một chương trình Go để đăng nhập và chạy MCP server.

[Bắt đầu](#start) · [Kết nối](#connect) · [Phân quyền](#access) · [Ví dụ](#workflows) · [Danh mục tool](#tools) · [Cấu hình](#config) · [Xử lý lỗi](#help) · [Phát triển](#dev)

<a id="start"></a>

## Bắt đầu

Chạy lệnh cài đặt tương ứng với hệ điều hành. Bộ cài tải đúng chương trình từ [GitHub Releases](https://github.com/duongbui234/telegram-mcp-go/releases), kiểm tra SHA-256 rồi thêm lệnh vào PATH của người dùng.

### Linux, macOS và WSL2

```sh
curl -fsSL https://raw.githubusercontent.com/duongbui234/telegram-mcp-go/main/install.sh | bash
```

### Windows PowerShell

```powershell
iex (irm https://raw.githubusercontent.com/duongbui234/telegram-mcp-go/main/install.ps1)
```

Mở terminal mới rồi chạy:

```sh
telegram-mcp-go
```

Nhấn **V** để dùng tiếng Việt rồi nhấn **Enter** để bắt đầu. Trình cài đặt mở trang lấy API ID và API hash, hướng dẫn quét mã QR, bật dịch vụ dùng chung rồi cho bạn chọn Codex CLI, Claude Code hoặc Claude Desktop. Mục T3 Code hiển thị thông tin để thêm kết nối local trong ứng dụng. Những lần sau, chạy lại `telegram-mcp-go` để kết nối thêm ứng dụng hoặc kiểm tra dịch vụ.

- Linux và WSL2 dùng dịch vụ systemd của người dùng. Xem [hướng dẫn của Microsoft](https://learn.microsoft.com/en-us/windows/wsl/systemd) để bật systemd trong WSL2 trước khi khởi động dịch vụ từ menu.
- Bộ cài cần một bản phát hành có menu. Nếu bản mới nhất còn cũ, bạn có thể biên dịch bằng hướng dẫn dưới đây rồi chạy `./telegram-mcp-go menu --vi`.

## Cài thủ công hoặc biên dịch từ mã nguồn

**Dùng bản ZIP dựng sẵn:** tải file ZIP đúng hệ điều hành tại [Releases](https://github.com/duongbui234/telegram-mcp-go/releases/latest) và đối chiếu với `SHA256SUMS`. Giải nén vào thư mục cố định, mở terminal tại đó và bắt đầu từ bước 2. Giữ nguyên đường dẫn chương trình sau khi cài đặt.

### 1. Biên dịch chương trình

Cài [Go 1.26 trở lên](https://go.dev/dl/) và Git. Trên Windows, dùng PowerShell và biên dịch với đuôi .exe.

```sh
git clone https://github.com/duongbui234/telegram-mcp-go.git
cd telegram-mcp-go
go build .
```

Trên Windows, biên dịch thêm chương trình chạy dịch vụ không mở cửa sổ:

```powershell
go build -ldflags=-H=windowsgui -o telegram-mcp-go-service.exe .
```

Đặt hai file trong cùng thư mục. Thiếu file thứ hai thì dịch vụ chạy trong một cửa sổ console, đóng cửa sổ đó là dịch vụ dừng.

### 2. Tạo cấu hình

Lấy `api_id` và `api_hash` từ [Telegram API development tools](https://my.telegram.org/apps). Chạy hai lệnh tương ứng với hệ điều hành trong terminal riêng rồi nhập hai giá trị khi được hỏi.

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

Trên điện thoại, mở **Telegram → Cài đặt → Thiết bị → Liên kết thiết bị máy tính** rồi quét mã QR. Nhập mật khẩu xác minh hai bước nếu được hỏi. Bỏ `--qr` nếu muốn dùng số điện thoại và mã xác nhận. Chờ thông báo `Telegram login verified.` trước khi cài dịch vụ.

`setup` tạo `.env` với `TELEGRAM_EXPOSED_TOOLS=read-only` và sinh Bearer Token ngẫu nhiên trong `http.env`. Các file đã có được giữ nguyên. Khi cài tự động, có thể truyền `TELEGRAM_API_ID` và `TELEGRAM_API_HASH` qua biến môi trường.

| Hệ điều hành | Thư mục cấu hình                                                     | Dịch vụ chạy nền                          |
| ---------------- | ------------------------------------------------------------------------ | --------------------------------------------- |
| Linux            | `$XDG_CONFIG_HOME/telegram-mcp-go` hoặc `~/.config/telegram-mcp-go` | systemd theo người dùng                    |
| macOS            | `~/Library/Application Support/telegram-mcp-go`                        | launchd LaunchAgent                           |
| Windows          | `%AppData%\telegram-mcp-go`                                            | Task Scheduler khi người dùng đăng nhập |

> [!CAUTION]
> Giữ kín mã đăng nhập, `.env`, `http.env` và `sessions/default.json`. Người có phiên hợp lệ có thể truy cập tài khoản.

### 3. Chạy một server dùng chung

Đặt chương trình ở đường dẫn cố định. Dừng tiến trình Telegram MCP đang giữ phiên này trước khi chuyển sang dịch vụ. Bỏ qua bước này nếu đã chạy server dùng chung tại `127.0.0.1:8765` với cùng token trong `http.env`.

```sh
./telegram-mcp-go service install
./telegram-mcp-go service start
./telegram-mcp-go service status
```

Trên Windows, thay `./telegram-mcp-go` bằng `.\telegram-mcp-go.exe` trong các ví dụ. Dịch vụ chạy theo tài khoản đăng nhập, lắng nghe tại `http://127.0.0.1:8765/mcp` và giữ khoá phiên độc quyền. macOS khởi động LaunchAgent ngay khi cài. Biến môi trường của tiến trình được ưu tiên hơn `.env`. Dịch vụ dùng `http.env` để xác thực.

Dùng `service restart` để nạp lại cấu hình, `service stop` để dừng tiến trình hoặc `service uninstall` để gỡ cả cấu hình tự khởi động. Lệnh gỡ giữ nguyên thông tin đăng nhập, phiên và cấu hình client. Dịch vụ đã cài thủ công vẫn được quản lý riêng.

### 4. Cấu hình client

Chỉ chạy lệnh cho các client bạn sử dụng. Thoát Claude Desktop trước khi cập nhật cấu hình.

```sh
./telegram-mcp-go configure codex
./telegram-mcp-go configure claude-code
./telegram-mcp-go configure claude-desktop
```

Hai lệnh đầu yêu cầu CLI tương ứng có trong `PATH` và dùng cấu hình MCP toàn cục của người dùng. Lệnh cho Desktop cập nhật `Claude/claude_desktop_config.json` trong thư mục cấu hình hệ điều hành. Nếu đã có cấu hình `telegram` khác, chương trình sẽ giữ nguyên. Bạn có thể tiếp tục sử dụng cấu hình cũ nếu nó đã kết nối đúng server.

Khởi động lại client rồi kiểm tra `get_me`. Mỗi client chạy `telegram-mcp-go bridge` qua stdio. Cầu nối đọc `http.env` và chuyển yêu cầu MCP tới dịch vụ HTTP chung. Cầu nối không mở phiên Telegram mới và không phụ thuộc vào cấu hình shell hay proxy Node.js.

<a id="connect"></a>

## Cấu hình client thủ công

| Nhu cầu                               | Giao thức                | Ai khởi chạy server?                                             |
| -------------------------------------- | ------------------------- | ------------------------------------------------------------------ |
| Một tiến trình client               | **stdio**           | Client chạy chương trình Go.                                   |
| Nhiều project hoặc client cùng lúc | **Streamable HTTP** | Bạn chạy một server. Các client cùng kết nối tới `/mcp`. |
| Client đời cũ                       | **SSE**             | Chạy với `--transport sse` và kết nối tới `/sse`.        |

### stdio

Với client dùng `mcpServers`, thay đường dẫn mẫu bằng đường dẫn tuyệt đối đến chương trình ở bước 1. Để trống tham số khi chạy server, vì `login` chỉ dùng để đăng nhập.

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

Một server giữ phiên đăng nhập Telegram. Mỗi project kết nối tới cùng một địa chỉ trên máy.

```mermaid
flowchart LR
    A["T3 Code · Project A"] -->|HTTP| M["Telegram MCP Go"]
    B["T3 Code · Project B"] -->|HTTP| M
    M -->|MTProto| T["Telegram"]
```

Nếu dịch vụ đã chạy, bỏ qua bước khởi động thủ công dưới đây và dùng token hiện có. Nếu chưa, dừng các tiến trình stdio đang dùng phiên này. Tạo token ngẫu nhiên trên máy, ví dụ bằng `openssl rand -hex 32`. Lưu token vào biến `TELEGRAM_MCP_HTTP_TOKEN` trong `.env` riêng của server. Giữ `TELEGRAM_SESSION_LOCK=exclusive`.

```sh
./telegram-mcp-go --transport http --host 127.0.0.1 --port 8765
```

Trong T3 Code, dùng một cấu hình MCP chung cho tất cả project trong môi trường. Thay mục stdio cũ và bỏ cấu hình riêng trùng tên ở từng project. Lưu token trong kho bí mật của client. Client cần được cấp cùng giá trị token với server.

| Trường | Giá trị                         |
| -------- | --------------------------------- |
| Name     | `telegram`                      |
| URL      | `http://127.0.0.1:8765/mcp`     |
| Header   | `Authorization: Bearer <token>` |

Mọi client dùng chung tài khoản, quyền và hạn mức của server. Nếu cần thông tin xác thực độc lập, hãy dùng các phiên riêng. Nên giữ server trên loopback. Khi truy cập từ xa, dùng TLS, Bearer Token và quy định rõ Host, Origin được phép.

**Kiểm tra kết nối.** Nạp lại client, kiểm tra `tools/list` rồi gọi `get_me` với `{}`. Xác nhận đúng tài khoản trước khi đọc lịch sử. Ở chế độ chỉ đọc, danh sách sẽ không có `send_message` và `delete_message`.

<a id="access"></a>

## Phân quyền

Trong menu terminal, chọn **6 Quyền truy cập**, rồi chọn **1 Chỉ đọc** hoặc **2 Tất cả tool**. Menu lưu lựa chọn và khởi động lại dịch vụ đang chạy do Telegram MCP Go quản lý. Kết nối lại MCP client để nạp danh sách tool mới.

Trình cài đặt bật 76 tool chỉ đọc. Khi chạy server thủ công mà chưa đặt quyền, mặc định `all` cho phép gửi tin, xoá lịch sử và thay đổi quyền quản trị bằng tài khoản của bạn. Đặt `TELEGRAM_EXPOSED_TOOLS` cho tiến trình chạy server rồi khởi động lại khi thay đổi. Sai tên tool sẽ khiến server không khởi động được.

| Giá trị                               | Quyền được cấp                                            |
| --------------------------------------- | -------------------------------------------------------------- |
| `none+get_me,list_chats,get_messages` | Chỉ ba tool được liệt kê                                 |
| `read-only`                           | 76 tool chỉ đọc                                             |
| `read-only+save_draft`                | Đọc và lưu nháp để duyệt                               |
| `read-only+send_message,send_file`    | Thêm quyền gửi tin và gửi file trong thư mục cho phép  |
| `all`                                 | Đủ 167 tool, tuỳ quyền tài khoản và chính sách server |

> [!TIP]
> Dùng `TELEGRAM_ALLOWED_CHAT_IDS` để giới hạn cả đọc lẫn ghi. `TELEGRAM_BLOCKED_CHAT_IDS` vẫn cho phép ghi. Nên bật bước xác nhận trên client khi thay đổi dữ liệu.

<a id="workflows"></a>

## Ví dụ sử dụng

> “Tóm tắt 20 tin gần nhất trong nhóm triển khai. Liệt kê quyết định, người phụ trách và hạn chót kèm ID tin nhắn. Ghi rõ những điểm chưa thống nhất.”

Tìm nhóm trước, sau đó thay `@example` bằng ID hoặc username của nhóm khi gọi các tool còn lại.

1. `list_chats` · `{"limit":20}`
2. `get_messages` · `{"chat_id":"@example","page":1,"page_size":20}`
3. `search_messages` · `{"chat_id":"@example","query":"deadline","limit":10}`

Dùng đúng ID Telegram trả về, kể cả dấu âm, hoặc username đã xác minh. Đọc lịch sử không đánh dấu tin đã đọc. Trợ lý AI phía client thực hiện tóm tắt nên nội dung có thể được chuyển tới nhà cung cấp mô hình. Hãy coi tin nhắn và tên file là dữ liệu chưa đáng tin cậy.

<details>
<summary>Duyệt bản nháp hoặc gửi tài liệu</summary>

Dùng `get_chat` để xác nhận người nhận. Bật `save_draft` nếu muốn duyệt nháp trong Telegram. Để gửi file, tạo thư mục riêng rồi cấu hình server như sau.

```dotenv
TELEGRAM_EXPOSED_TOOLS=read-only+send_file
TELEGRAM_ALLOWED_ROOTS=/absolute/path/to/outbox
TELEGRAM_SERVER_ROOTS_ONLY=1
TELEGRAM_FILE_EXTENSIONS=send_file:.pdf
```

Đặt `report.pdf` vào thư mục trên. Sau khi xác nhận người nhận và file, gọi `send_file` với các tham số sau.

```json
{"chat_id":"@example","file_path":"report.pdf","force_document":true}
```

</details>

<a id="tools"></a>

## Danh mục tool

Mở từng nhóm để xem tên tool. Dùng `tools/list` để xem tham số của các tool đang bật. Danh sách đầy đủ nằm trong [catalog.go](internal/app/catalog.go); mỗi tool được khai báo bằng [spec.go](internal/app/spec.go).

<details>
<summary><strong>Tài khoản · 2</strong></summary>

**Chỉ đọc** · `get_me`, `list_accounts`

</details>

<details>
<summary><strong>Cuộc trò chuyện và chủ đề · 21</strong></summary>

**Chỉ đọc** · `get_chats`, `list_topics`, `list_forum_topic_icons`, `list_chats`, `get_chat`, `search_public_chats`, `resolve_username`, `get_full_chat`, `get_common_chats`, `get_message_read_by`, `get_message_link`

**Cần cấp thêm quyền** · `subscribe_public_channel`, `mark_topic_as_read`, `enable_forum_topics`, `create_forum_topic`, `edit_forum_topic`, `delete_forum_topic`, `mute_chat`, `unmute_chat`, `archive_chat`, `unarchive_chat`

</details>

<details>
<summary><strong>Tin nhắn · 42</strong></summary>

**Chỉ đọc** · `get_messages`, `get_scheduled_messages`, `list_inline_buttons`, `list_messages`, `get_message_context`, `get_send_as`, `search_messages`, `search_global`, `search_public_posts`, `get_history`, `get_pinned_messages`, `list_calls`, `get_message_reactions`, `get_drafts`

**Cần cấp thêm quyền** · `send_message`, `send_scheduled_message`, `delete_scheduled_message`, `press_inline_button`, `prolong_web_view`, `set_default_send_as`, `forward_message`, `forward_messages`, `edit_message`, `delete_message`, `report_spam`, `delete_chat_history`, `delete_messages_bulk`, `pin_message`, `unpin_message`, `unpin_all_messages`, `send_typing`, `mark_as_read`, `mark_messages_read`, `reply_to_message`, `create_poll`, `vote_poll`, `send_reaction`, `remove_reaction`, `save_draft`, `clear_draft`, `export_unread_messages`, `export_chat_history`

</details>

<details>
<summary><strong>Ảnh, video và tài liệu · 18</strong></summary>

**Chỉ đọc** · `get_media_info`, `get_sticker_sets`, `get_gif_search`, `list_photos`, `transcribe_voice`, `open_photo`, `get_photo_sheet`, `view_video`, `inspect_document`

**Cần cấp thêm quyền** · `send_file`, `send_album`, `edit_message_media`, `download_media`, `send_voice`, `upload_file`, `send_sticker`, `send_gif`, `prepare_upload`

</details>

<details>
<summary><strong>Danh bạ · 18</strong></summary>

**Chỉ đọc** · `list_contacts`, `search_contacts`, `get_contact_ids`, `get_direct_chat_by_contact`, `get_contact_chats`, `get_last_interaction`, `resolve_phone`, `export_contacts`, `get_blocked_users`, `list_contact_aliases`

**Cần cấp thêm quyền** · `add_contact`, `delete_contact`, `block_user`, `unblock_user`, `import_contacts`, `send_contact`, `set_contact_alias`, `delete_contact_alias`

</details>

<details>
<summary><strong>Nhóm và kênh · 26</strong></summary>

**Chỉ đọc** · `get_participants`, `get_admins`, `get_member_admin_status`, `get_banned_users`, `get_recent_actions`

**Cần cấp thêm quyền** · `create_group`, `invite_to_group`, `leave_chat`, `create_channel`, `upgrade_group_to_supergroup`, `edit_chat_title`, `edit_chat_photo`, `edit_chat_about`, `delete_chat_photo`, `promote_admin`, `demote_admin`, `ban_user`, `unban_user`, `remove_user`, `set_default_chat_permissions`, `toggle_slow_mode`, `edit_admin_rights`, `get_invite_link`, `join_chat_by_link`, `export_chat_invite`, `import_chat_invite`

</details>

<details>
<summary><strong>Thư mục · 11</strong></summary>

**Chỉ đọc** · `get_folder_limits`, `get_folder_snapshot`, `list_folders`, `get_folder`, `get_chatlist_invite`

**Cần cấp thêm quyền** · `update_folder`, `create_folder`, `add_chat_to_folder`, `remove_chat_from_folder`, `delete_folder`, `reorder_folders`

</details>

<details>
<summary><strong>Hồ sơ và quyền riêng tư · 10</strong></summary>

**Chỉ đọc** · `get_privacy_settings`, `get_full_user`, `get_bot_info`, `get_user_photos`, `get_user_status`

**Cần cấp thêm quyền** · `update_profile`, `set_profile_photo`, `delete_profile_photo`, `set_privacy_settings`, `set_bot_commands`

</details>

<details>
<summary><strong>Sự kiện và mốc đồng bộ · 8</strong></summary>

**Chỉ đọc** · `wait_for_events`, `get_messages_after`, `get_messages_after_batch`, `wait_for_new_message`, `wait_for_settled_message`, `incoming_feed_status`

**Cần cấp thêm quyền** · `enable_incoming_feed`, `disable_incoming_feed`

</details>

<details>
<summary><strong>Cộng đồng · 2</strong></summary>

**Chỉ đọc** · `list_communities`, `get_community_chats`

</details>

<details>
<summary><strong>Thống kê · 2</strong></summary>

**Chỉ đọc** · `get_channel_stats`, `get_message_stats`

</details>

<details>
<summary><strong>Trả lời nhanh · 2</strong></summary>

**Chỉ đọc** · `get_quick_replies`

**Cần cấp thêm quyền** · `set_quick_reply`

</details>

<details>
<summary><strong>Emoji tuỳ chỉnh · 3</strong></summary>

**Chỉ đọc** · `get_custom_emoji_packs`, `get_custom_emoji_pack`, `preview_custom_emoji`

</details>

<details>
<summary><strong>Truyền file cục bộ · 2</strong></summary>

**Chỉ đọc** · `prepare_media_stream`

**Cần cấp thêm quyền** · `send_local_document`

</details>

<a id="config"></a>

## Cấu hình chi tiết

<details>
<summary><strong>Tài khoản và phiên đăng nhập</strong></summary>

- Để dùng hai tài khoản, đặt `TELEGRAM_SESSION_NAME=default` và `TELEGRAM_SESSION_NAME_WORK=work`, sau đó chạy `./telegram-mcp-go login --label work`. Giữ cả hai biến khi chạy server. Tên phiên là tên file đơn giản. Nhãn được chuyển thành chữ thường và dấu gạch nối thành gạch dưới.
- Khi có nhiều tài khoản, hầu hết thao tác đọc không chỉ định `account` sẽ chạy song song trên tất cả tài khoản. Hãy chỉ định `account` khi ghi, dùng `resolve_phone`, đọc theo lô với `get_messages_after_batch` hoặc lưu ảnh qua `save_path`.
- Dùng `TELEGRAM_EXPECTED_USERNAME` để kiểm tra đúng tài khoản trước khi phục vụ. Thêm hậu tố như `_WORK` để đặt riêng cho từng tài khoản. Các biến mô tả thiết bị gồm `TELEGRAM_DEVICE_MODEL`, `TELEGRAM_SYSTEM_VERSION`, `TELEGRAM_APP_VERSION`, `TELEGRAM_LANG_CODE`, `TELEGRAM_SYSTEM_LANG_CODE` và `TELEGRAM_LANG_PACK`.
- Có thể nạp phiên Telethon đã xác thực vào bộ nhớ qua `TELEGRAM_SESSION_STRING` hoặc `TELEGRAM_SESSION_STRING_WORK`. Với tài khoản mặc định, `TELEGRAM_SESSION_STRINGS` được ưu tiên hơn biến số ít. Phân tách các phiên độc lập của cùng tài khoản bằng dấu phẩy, chấm phẩy hoặc khoảng trắng. Mỗi tiến trình giữ một phiên còn trống trên máy.
- Giữ `TELEGRAM_SESSION_LOCK=exclusive`. Chế độ `shared` cho phép nhiều tiến trình mở cùng một phiên ngoài nhóm phiên. Khoá chỉ có tác dụng trên máy hiện tại.

</details>

<details>
<summary><strong>Kết nối, thời gian chờ và proxy</strong></summary>

- `--transport http` phục vụ Streamable HTTP không lưu trạng thái MCP tại `/mcp`. Với SSE, dùng `--transport sse` và `/sse`. Mặc định là `MCP_HOST=127.0.0.1` và `MCP_PORT=8765`. Tham số `--host` và `--port` được ưu tiên.
- `TELEGRAM_MCP_HTTP_TOKEN` bắt buộc khi lắng nghe ngoài loopback. HTTP thuần có thể làm lộ token trên mạng. Dùng TLS khi đi qua reverse proxy. Mặc định Host và Origin chỉ chấp nhận loopback. `MCP_ALLOWED_HOSTS` nhận danh sách host kèm cổng, `MCP_ALLOWED_ORIGINS` nhận origin kèm giao thức. Phân tách bằng dấu phẩy và nhập chính xác từng giá trị.
- `TELEGRAM_TOOL_TIMEOUT_SECONDS` mặc định là 55 giây, đặt 0 để tắt giới hạn. `TELEGRAM_FLOOD_SLEEP_THRESHOLD` mặc định là 60 giây. Tool có thể hết thời gian trước khi Telegram cho phép thử lại.
- `TELEGRAM_PROXY_TYPE` hỗ trợ `socks5`, `socks4`, `http` (CONNECT) và `mtproxy`. Đặt thêm `TELEGRAM_PROXY_HOST`, `TELEGRAM_PROXY_PORT`. Các biến tuỳ chọn dùng cùng tiền tố với `USERNAME`, `PASSWORD`, `RDNS` hoặc `SECRET`. MTProxy yêu cầu `SECRET`. Cấu hình theo tài khoản được ưu tiên.

</details>

<details>
<summary><strong>Lịch sử và thao tác với tin nhắn</strong></summary>

- Dùng `offset_id` bằng ID cũ nhất trong kết quả để lấy trang trước và `topic_id` để giới hạn chủ đề. ID người dùng là số dương. Nhóm, kênh và siêu nhóm dùng ID có dấu do server trả về. Mặc định thời gian là UTC nếu không chỉ định múi giờ.
- Mỗi trang hoặc lượt tra theo ID hỗ trợ tối đa 100 tin. Sau khi lọc, kết quả có thể ít hơn. Dùng `mark_messages_read` với `dry_run=true` để kiểm tra trước khi đánh dấu đã đọc.
- Xoá hàng loạt kiểm tra các ID rồi xử lý từng lô 100 tin. Một số lô có thể đã thành công khi xảy ra lỗi. Kiểm tra kết quả trước khi thử lại. Tuỳ chọn bình chọn được đánh số từ 0. Đáp án đúng trong câu đố có dạng `{"text":"answer","correct":true}`.

</details>

<details>
<summary><strong>Giới hạn cuộc trò chuyện và file</strong></summary>

Hai tool tài khoản không chịu bộ lọc chat.

- `TELEGRAM_ALLOWED_CHAT_IDS` nhận các ID hoặc @username cách nhau bằng dấu phẩy, có thể thêm `:topic`. `TELEGRAM_BLOCKED_CHAT_IDS` chặn đọc và ẩn kết quả ghi thành công nhưng vẫn cho ghi. `TELEGRAM_READ_STATUS_CHAT_IDS` nhận các ID dạng số để giới hạn thao tác với trạng thái đã đọc.
- Khai báo thư mục gốc qua đối số dòng lệnh hoặc `TELEGRAM_ALLOWED_ROOTS`. Client chỉ có thể thu hẹp phạm vi. Khi client không cung cấp thư mục, server từ chối truy cập trừ khi đặt `TELEGRAM_ALLOW_SERVER_ROOTS_FALLBACK=1`. Dùng `TELEGRAM_SERVER_ROOTS_ONLY=1` để chỉ dùng thư mục phía server. `TELEGRAM_ROOTS_TIMEOUT_SECONDS` mặc định là 5 giây.
- Định dạng `TELEGRAM_FILE_EXTENSIONS` là `tool:.pdf,.txt;other:.jpg`. `TELEGRAM_DOWNLOAD_SUBDIR` mặc định là `downloads`. Thư mục gốc không được trùng, chứa hoặc nằm trong thư mục cấu hình. Tránh cấp quyền vào nơi lưu bí mật.

Truyền file thông thường giới hạn 200 MiB mỗi file, 100 MiB với tin thoại OGG Opus và 10 MiB với sticker WebP. File tải về chỉ xuất hiện ở đường dẫn đích khi hoàn tất và không ghi đè file có sẵn. Xuất JSON tối đa 200 MiB. Mặc định `resume=true` bỏ qua các chat đã xuất xong nếu cấu hình khớp. Dùng đường dẫn mới để xuất lại từ đầu.

</details>

<details>
<summary><strong>Danh bạ và quản trị</strong></summary>

- `set_contact_alias` gắn bí danh với ID chat, @username hoặc số điện thoại quốc tế đã xác minh. Khi tra cứu, server chuẩn hoá khoảng trắng và chữ hoa thường. Dùng `replace=true` để gán lại. Bí danh được lưu riêng theo nhãn và ID người dùng tại `aliases.json` trong thư mục cấu hình hoặc `TELEGRAM_ALIASES_FILE`. Giữ file riêng tư và ngoài thư mục truyền file.
- Số điện thoại cần dấu + và 7–15 chữ số gồm mã quốc gia. Có thể dùng khoảng trắng, ngoặc đơn, gạch nối và dấu chấm. `TELEGRAM_RESOLVE_PHONE_MAX_PER_DAY` và `TELEGRAM_RESOLVE_PHONE_MIN_INTERVAL_SECONDS` giới hạn số lượt và khoảng cách tra cứu. Đặt 0 để tắt từng giới hạn. Bộ đếm làm mới lúc 0 giờ UTC và lưu tại `phone-quota.json` hoặc `TELEGRAM_RESOLVE_PHONE_STATE_FILE`. Không thể nhập liên hệ theo số điện thoại khi đang giới hạn danh sách chat được phép.
- Kiểm tra `get_member_admin_status` trước khi sửa quyền. Dùng `edit_admin_rights` với `mode="patch"` để giữ các quyền không chỉ định. Mặc định `replace` đặt lại các quyền bị bỏ qua. `promote_admin` mặc định cấp nhiều quyền. Trong siêu nhóm, `remove_user` cấm tạm thời rồi bỏ cấm. Kiểm tra lại trạng thái nếu một bước thất bại.
- Lấy `revision` từ `get_folder_snapshot` và truyền vào `expected_revision` của `update_folder`. Bản sửa `{"exclude_muted":true}` giữ nguyên các trường còn lại. Danh sách chat được truyền vào sẽ thay toàn bộ danh sách tương ứng. Telegram không đảm bảo cập nhật nguyên tử giữa các thiết bị. Khi dùng bộ lọc chat, server tắt chức năng lấy toàn bộ cấu hình thư mục và sửa từng phần. Thư mục chia sẻ chỉ cho đọc.
- `set_privacy_settings` hỗ trợ `status`, `phone` và `profile_photo`. Server gộp ngoại lệ với quy tắc hiện có và ưu tiên `disallow_users` khi trùng. `get_privacy_settings` đọc quyền xem lần hoạt động cuối. Đặt lệnh bot yêu cầu phiên của chính bot đó.
- Ảnh hồ sơ và ảnh nhóm dùng JPEG hoặc PNG tối đa 50 MiB. Truyền ID ảnh dưới dạng chuỗi thập phân để giữ đủ chữ số. Gọi `delete_profile_photo` mà bỏ qua ID sẽ xoá ảnh hiện tại.
- Thống kê phụ thuộc quyền Telegram cấp cho tài khoản. Server từ chối ghi đè mẫu trả lời nhanh chứa nhiều tin để tránh mất nội dung.

</details>

<details>
<summary><strong>Sự kiện và mốc đồng bộ</strong></summary>

Gọi `wait_for_events` với `{"after_seq":-1}` để bắt đầu từ hiện tại. Ở lần kế tiếp, truyền lại `boot` và dùng `last_seq` làm `after_seq`. Mỗi tài khoản lưu tạm thông tin tin nhắn riêng và nhóm trong bộ nhớ. `TELEGRAM_EVENT_LOG_SIZE` mặc định là 2000, đặt 0 để tắt đọc theo mốc. Nếu `gap` hoặc `reset` là true, đọc bù từ lịch sử. Lưu `next_after_id` của từng chat từ `get_messages_after`. Có thể dùng `get_messages_after_batch` với `{"checkpoints":[{"chat_id":42,"after_id":120}]}` cho tối đa 20 chat. Chỉ định tài khoản khi theo dõi nhiều tài khoản.

`wait_for_new_message` liệt kê chat có tin đang chờ. `wait_for_settled_message` lấy một đợt tin sau khi ngừng nhận tin mới trong 6 giây theo mặc định. Luồng JSONL dùng chung hàng đợi này nên chỉ chọn một cách tiêu thụ. Bật bằng `enable_incoming_feed` hoặc đặt `TELEGRAM_EVENT_FEED=true` khi đã bật nhóm tool sự kiện. File mặc định là `incoming_feed.jsonl` trong thư mục cấu hình. Có thể đặt `TELEGRAM_EVENT_FEED_FILE` thành đường dẫn tuyệt đối trong thư mục riêng có sẵn, ngoài thư mục truyền file. File chứa ID và số lượng tin, không chứa nội dung. Hãy bảo vệ và luân chuyển file định kỳ.

</details>

<details>
<summary><strong>Ảnh, tài liệu và chuyển lời nói thành văn bản</strong></summary>

- `open_photo` lấy ảnh hồ sơ hiện tại, ảnh theo ID trong 100 kết quả đầu hoặc ảnh từ tin nhắn. `get_photo_sheet` ghép tối đa 24 ảnh. Muốn lưu ảnh hoặc emoji, bật `download_media` và đặt `save_path` trong thư mục được phép.
- `inspect_document` trả về ảnh hoặc tối đa 60.000 ký tự. Cài Poppler (`pdftotext` và `pdftoppm`) để trích chữ từ 100 trang PDF đầu tiên hoặc xem ảnh trang đầu nếu không tìm thấy chữ.
- Cài `ffmpeg` và `ffprobe` cho `view_video`. Mặc định lấy 8 khung hình, tối đa 16. Giới hạn đầu vào mặc định là `TELEGRAM_VIDEO_MAX_MB=200`. Đặt `transcribe=false` để bỏ qua âm thanh.
- Chức năng chuyển giọng nói thành chữ mặc định tắt. Đặt `TELEGRAM_TRANSCRIBE_ENGINE` thành `telegram` cho tin thoại và video tròn, hoặc `whisper` để chạy Whisper CLI trên máy (`TELEGRAM_TRANSCRIBE_WHISPER_MODEL=small`). Whisper có thể tải mô hình trong lần đầu.
- Chọn `groq` với `GROQ_API_KEY` hoặc `openai` với `TELEGRAM_TRANSCRIBE_OPENAI_URL` cho phép gửi âm thanh tới nhà cung cấp đó, kể cả âm thanh từ `view_video` theo mặc định và khi chỉ có quyền đọc. Địa chỉ tương thích OpenAI cần HTTPS hoặc HTTP loopback. Cấu hình thêm `TELEGRAM_TRANSCRIBE_OPENAI_API_KEY` và `TELEGRAM_TRANSCRIBE_OPENAI_MODEL` nếu cần. Tool không thể tự đổi nhà cung cấp. Đặt `TELEGRAM_TRANSCRIBE=off` để tắt tất cả.

</details>

<details>
<summary><strong>Truyền file qua HTTP</strong></summary>

Ba tool này yêu cầu `--transport http`. Giữ kín URL tải lên và token đọc luồng. Loại các giá trị đó khỏi nhật ký truy cập.

- `prepare_upload` yêu cầu `TELEGRAM_MEDIA_BASE_URL` (HTTPS hoặc HTTP loopback) và một thư mục được phép. Với client không lưu trạng thái, dùng thư mục do server quy định hoặc bật cơ chế dự phòng. Gửi PUT tối đa 200 MiB tới URL dùng một lần trong vòng một giờ. File nằm trên máy đến khi được xoá. Muốn gửi lên Telegram cần gọi tool gửi riêng.
- `prepare_media_stream` và `send_local_document` yêu cầu kết nối loopback trực tiếp, nhãn tài khoản và ID số của người dùng trong chat riêng. Đặt `TELEGRAM_LOCAL_STREAM_GRANT` thành đường dẫn tuyệt đối ngoài thư mục truyền file. Tạo file JSON thuộc sở hữu người chạy server và không dùng liên kết tượng trưng. Trên Unix dùng quyền 0600. Trên Windows chỉ cấp quyền cho chủ sở hữu, SYSTEM và nhóm Administrators cục bộ.
- Để đọc MP4, MOV hoặc tin thoại nhận được, dùng `{"account":"demo","chat_id":42,"message_ids":[123],"expires":0}`. Thay 0 bằng thời điểm hết hạn Unix theo giây trong vòng một giờ tới. Dùng Bearer Token trả về một lần trong 60 giây với `POST /media/stream`. Vị trí đọc tiếp phải là bội số của 512 KiB.
- Để gửi MP4 dưới dạng tài liệu, dùng `{"action":"send_document","account":"demo","chat_id":42,"path":"/private/clip.mp4","size":12345,"sha256":"<hex>","expires":0}`. Điền đúng đường dẫn, số byte, SHA-256 viết thường và thời điểm hết hạn trong vòng 30 phút tới. Server xoá file cấp quyền trước khi tải lên. Kiểm tra chat đích trước khi gửi lại nếu chưa rõ kết quả.

</details>

<a id="help"></a>

## Xử lý lỗi

| Hiện tượng                | Cách kiểm tra                                                                                                 |
| ---------------------------- | --------------------------------------------------------------------------------------------------------------- |
| Phiên đang bận            | Dừng tiến trình giữ phiên. Nếu cần nhiều client cùng lúc, dùng chung một server HTTP.               |
| Phiên chưa xác thực      | Kiểm tra người dùng hệ điều hành và nhãn tài khoản rồi chạy `login --qr` trong terminal riêng. |
| Không kết nối được `127.0.0.1:8765` | Dịch vụ chưa chạy. Chạy `service start`. Nếu Windows mở cửa sổ console, cập nhật lên bản có `telegram-mcp-go-service.exe` rồi chạy `service restart`. |
| HTTP 401 sau khi cài lại | Chọn **3 Bật dịch vụ** trong menu để nạp lại token từ `http.env`. Mở lại client dùng bridge và cập nhật token đã lưu ở các client kết nối trực tiếp. |
| HTTP 403 | Kiểm tra Host hoặc Origin khi gọi `/mcp`. |
| Thiếu tool                  | Kiểm tra biến môi trường, khởi động lại server và nạp lại danh sách tool trên client.             |
| Bị từ chối truy cập file | Kiểm tra thư mục được phép, đuôi file và đường dẫn đích. Server không ghi đè file đã tải. |

<a id="dev"></a>

## Phát triển

```sh
go mod verify
go vet ./...
go test ./...
go test -race -cover ./...
```

Cấu trúc mã: [GLOSSARY.md](GLOSSARY.md) định nghĩa các khái niệm, [docs/adr](docs/adr) ghi lại các quyết định thiết kế.

| Đường dẫn                                                                   | Trách nhiệm                                                                |
| ------------------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| `main.go`                                                                     | Dòng lệnh: cờ, `login`, `service run`, các lệnh quản lý           |
| `internal/config`                                                             | Đọc `.env` và biến môi trường một lần vào `Config` có kiểu   |
| `internal/app`                                                                | Tài khoản, danh mục tool và handler, vòng đời server                  |
| `internal/gate`                                                               | Tìm chat và áp dụng danh sách cho phép, chặn, topic, read-status      |
| `internal/files`                                                              | Thư mục được phép: mở, ghi, tải xuống, tải lên, grant             |
| `internal/transport`                                                          | stdio, Streamable HTTP, SSE, lớp chặn HTTP và bridge stdio                |
| `internal/setup`                                                              | `setup`, `service`, `configure`                                        |
| `internal/proxy`, `internal/state`, `internal/console`, `internal/fail` | Kết nối proxy, file JSON dùng chung, nhập từ terminal, lỗi dùng chung |

Bộ kiểm thử dùng phản hồi Telegram giả lập. Cài FFmpeg, Ghostscript và Poppler để chạy các bài kiểm thử video và PDF. [CI](.github/workflows/ci.yml) biên dịch cho Linux amd64, macOS arm64 và Windows amd64.

Dự án dùng [gotd](https://github.com/gotd/td) và [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk). Bản Go được phát triển độc lập, đối chiếu 167 tên tool với [chigwell/telegram-mcp tại db0b194](https://github.com/chigwell/telegram-mcp/tree/db0b1944bb396c538b75e9e7befe54013c64a737). Định dạng kết quả, cách lưu phiên và cấu hình có thể khác bản Python.

[Apache License 2.0](LICENSE) · [NOTICE](NOTICE)
