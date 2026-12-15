package app

import (
	"encoding/json"
	"math"

	"github.com/duongbui234/telegram-mcp-go/internal/gate"
)

var telegramTools = []tool{
	spec("get_chats", "Get a paginated list of chats.", true, false, "", "page page_size include_last_message", (*request).chats),
	spec("subscribe_public_channel", "Subscribe (join) to a public channel or supergroup by username or ID.", false, true, "channel", "", (*request).chats, byChannel),
	spec("list_topics", "Retrieve forum topics from a supergroup with the forum feature enabled.", true, false, "chat_id", "limit offset_topic search_query", (*request).chats, as(gate.Forum), maxLimit(200)),
	spec("mark_topic_as_read", "Mark all messages as read in a specific forum topic of a supergroup.", false, true, "chat_id topic_id", "", (*request).chats, as(gate.Write|gate.Status)),
	spec("list_forum_topic_icons", "List the custom emoji Telegram allows as forum topic icons.", true, false, "", "", (*request).chats),
	spec("enable_forum_topics", "Enable Telegram forum topics for a supergroup.", false, true, "chat_id", "tabs", (*request).chats),
	spec("create_forum_topic", "Create a Telegram forum topic in a forum-enabled supergroup.", false, true, "chat_id title", "icon_color icon_emoji_id", (*request).chats),
	spec("edit_forum_topic", "Edit a forum topic in a forum-enabled supergroup. Pass only the fields to change.", false, true, "chat_id topic_id", "title icon_emoji_id closed hidden", (*request).chats),
	spec("delete_forum_topic", "Delete a forum topic together with all of its messages. This cannot be undone.", false, true, "chat_id topic_id", "", (*request).chats),
	spec("list_chats", "List available chats with metadata.", true, false, "", "chat_type limit unread_only unmuted_only archived with_about include_last_message", (*request).chats),
	spec("get_chat", "Get detailed information about a specific chat.", true, false, "chat_id", "", (*request).chats),
	spec("search_public_chats", "Search for public chats, channels, or bots by username or title.", true, false, "query", "limit", (*request).chats),
	spec("resolve_username", "Resolve a username to a user, channel, or chat ID with structured metadata.", true, false, "username", "", (*request).chats, onUsername(func(r *request) string { return string(r.Username) })),
	spec("get_full_chat", "Get full info of a channel or group including description/about text.", true, false, "chat_id", "", (*request).chats),
	spec("mute_chat", "Mute notifications for a chat.", false, true, "chat_id", "", (*request).chats),
	spec("unmute_chat", "Unmute notifications for a chat.", false, true, "chat_id", "", (*request).chats),
	spec("archive_chat", "Archive a chat.", false, true, "chat_id", "", (*request).chats),
	spec("unarchive_chat", "Unarchive a chat.", false, true, "chat_id", "", (*request).chats),
	spec("get_common_chats", "List chats shared with a specific user.", true, false, "user_id", "limit max_id", (*request).chats, byUser),
	spec("get_message_read_by", "List user IDs who have read a specific message.", true, false, "chat_id message_id", "", (*request).chats, as(gate.Status)),
	spec("get_message_link", "Export a t.me/... link for a specific message.", true, false, "chat_id message_id", "thread", (*request).chats),
	spec("get_messages", "Get paginated messages from a specific chat, or exact messages by ID.", true, false, "chat_id", "page page_size topic_id message_ids offset_id", (*request).messages, as(gate.Forum)),
	spec("send_message", "Send immediately to the specified Telegram chat. Verify the recipient before sending.", false, true, "chat_id message", "parse_mode format_date custom_emojis reply_to silent topic_id", (*request).messages),
	spec("send_scheduled_message", "Schedule a message to be sent at a future time.", false, true, "chat_id message schedule_date", "parse_mode topic_id silent", (*request).messages),
	spec("get_scheduled_messages", "List all scheduled (pending) messages in a chat.", true, false, "chat_id", "", (*request).messages),
	spec("delete_scheduled_message", "Delete one or more scheduled (pending) messages from a chat.", false, true, "chat_id message_ids", "", (*request).messages),
	spec("list_inline_buttons", "List inline buttons with their message IDs and zero-based indexes.", true, false, "chat_id", "message_id limit", (*request).messages, textIDs),
	spec("press_inline_button", "Select a single button by text or zero-based index. May trigger external actions.", false, true, "chat_id", "message_id button_text button_index", (*request).messages, textIDs),
	spec("prolong_web_view", "Keep an open inline Mini App active for another 60 seconds.", false, false, "chat_id query_id", "", (*request).messages),
	spec("list_messages", "Retrieve messages with optional filters.", true, false, "chat_id", "limit search_query from_date to_date topic_id offset_id", (*request).messages, as(gate.Forum)),
	spec("get_message_context", "Retrieve context around a specific message.", true, false, "chat_id message_id", "context_size", (*request).messages),
	spec("get_send_as", "List Telegram's allowed send-as peers for this destination where supported.", true, false, "chat_id", "", (*request).messages),
	spec("set_default_send_as", "Save which identity this account posts as in a supergroup.", false, false, "chat_id send_as", "", (*request).messages),
	spec("forward_message", "Forward a message (or several) from a source chat to a destination chat.", false, true, "from_chat_id message_id to_chat_id", "expand_album topic_id send_as drop_author silent drop_media_captions schedule_date", (*request).messages, toChat, batch("message_id")),
	spec("forward_messages", "Forward messages from a source chat to a destination chat.", false, true, "from_chat_id message_ids to_chat_id", "silent topic_id send_as drop_author drop_media_captions schedule_date", (*request).messages, toChat),
	spec("edit_message", "Edit a message you sent.", false, true, "chat_id message_id new_text", "parse_mode format_date custom_emojis", (*request).messages),
	spec("delete_message", "Delete a message by ID. The message must belong to chat_id. Otherwise nothing is deleted.", false, true, "chat_id message_id", "", (*request).messages),
	spec("report_spam", "Report a new incoming Telegram chat as spam when Telegram allows it.", false, true, "chat_id", "", (*request).messages),
	spec("delete_chat_history", "Clear chat history through max_id. Omitting max_id clears all history.", false, true, "chat_id", "max_id revoke", (*request).messages, messageMaxID),
	spec("delete_messages_bulk", "Delete messages from a chat in batches of up to 100 IDs.", false, true, "chat_id message_ids", "revoke", (*request).messages, manyIDs),
	spec("pin_message", "Pin a message in a chat.", false, true, "chat_id message_id", "notify", (*request).messages),
	spec("unpin_message", "Unpin a message in a chat.", false, true, "chat_id message_id", "", (*request).messages),
	spec("unpin_all_messages", "Unpin all pinned messages in a chat.", false, true, "chat_id", "", (*request).messages),
	spec("send_typing", "Show the typing... indicator in a chat for a number of seconds, then clear it.", false, false, "chat_id", "seconds topic_id", (*request).messages),
	spec("mark_as_read", "Mark all messages as read in a chat.", false, true, "chat_id", "", (*request).messages, as(gate.Write|gate.Status)),
	spec("mark_messages_read", "Verify all incoming IDs through the last supplied ID before marking read. Use dry_run to preview.", false, true, "chat_id message_ids", "dry_run", (*request).messages, as(gate.Write|gate.Status)),
	spec("reply_to_message", "Reply to a specific message in a chat.", false, true, "chat_id message_id text", "parse_mode format_date custom_emojis silent topic_id", (*request).messages),
	spec("search_messages", "Search for messages in a chat by text.", true, false, "chat_id query", "limit topic_id offset_id", (*request).messages, as(gate.Forum)),
	spec("search_global", "Search for messages across all of the account's chats by text content.", true, false, "query", "page page_size cursor", (*request).messages),
	spec("search_public_posts", "Search public Telegram posts. Use check_only to check quota without searching.", true, false, "query", "limit cursor check_only", (*request).messages),
	spec("get_history", "Get recent messages, newest first. Continue with offset_id set to the oldest returned ID.", true, false, "chat_id", "limit topic_id offset_id", (*request).messages, as(gate.Forum)),
	spec("get_pinned_messages", "Get the latest 100 pinned messages in a chat.", true, false, "chat_id", "", (*request).messages),
	spec("list_calls", "List voice and video calls from the account's call log, newest first.", true, false, "", "chat_id from_date to_date limit", (*request).messages),
	spec("create_poll", "Create a poll in a chat using Telegram's native poll feature.", false, true, "chat_id question options", "multiple_choice quiz_mode public_votes close_date topic_id silent", (*request).messages),
	spec("vote_poll", "Vote in an existing Telegram poll, replacing the current vote if allowed.", false, true, "chat_id message_id option_indices", "", (*request).messages),
	spec("send_reaction", "Send a reaction to a message.", false, false, "chat_id message_id emoji", "big", (*request).messages),
	spec("remove_reaction", "Remove your reaction from a message.", false, true, "chat_id message_id", "", (*request).messages),
	spec("get_message_reactions", "Get the list of reactions on a message.", true, false, "chat_id message_id", "limit", (*request).messages),
	spec("save_draft", "Save a draft in Telegram for manual review. This does not send it.", false, false, "chat_id message", "reply_to_msg_id no_webpage parse_mode topic_id", (*request).messages),
	spec("get_drafts", "Get all draft messages across all chats.", true, false, "", "", (*request).messages),
	spec("clear_draft", "Clear/delete a draft from a specific chat.", false, true, "chat_id", "", (*request).messages),
	spec("export_unread_messages", "Export all unread messages from one or more chats to a JSON file.", false, false, "chat_ids output_path", "resume include_media_metadata", (*request).messages, as(gate.Read)),
	spec("export_chat_history", "Export the complete message history (or up to limit/offset_date) of one or more chats to a JSON file.", false, false, "chat_id output_path", "resume include_media_metadata limit offset_date", (*request).messages, ungated, unbounded, batch("chat_id")),
	spec("send_file", "Send a file under an allowed root. Use force_document for original image bytes.", false, true, "chat_id file_path", "caption topic_id schedule_date force_document parse_mode custom_emojis silent file_name", (*request).media, batch("file_path")),
	spec("send_album", "Send 2 to 10 photos/videos as one Telegram media group (album).", false, true, "chat_id file_paths", "caption topic_id schedule_date parse_mode custom_emojis silent", (*request).media),
	spec("edit_message_media", "Replace the media in one message you sent.", false, true, "chat_id message_id file_path", "caption parse_mode", (*request).media),
	spec("download_media", "Download media from a message in a chat.", false, true, "chat_id message_id", "file_path media_id include_metadata", (*request).media, as(gate.Read)),
	spec("send_voice", "Send a voice message to a chat. File must be an OGG/OPUS voice note.", false, true, "chat_id file_path", "topic_id silent", (*request).media),
	spec("upload_file", "Upload a local file to Telegram and return upload metadata.", false, true, "file_path", "", (*request).media),
	spec("get_media_info", "Get info about media in a message.", true, false, "chat_id message_id", "", (*request).media),
	spec("get_sticker_sets", "Get all sticker sets.", true, false, "", "", (*request).media),
	spec("send_sticker", "Send a sticker to a chat. File must be a valid .webp sticker file.", false, true, "chat_id file_path", "topic_id silent", (*request).media),
	spec("get_gif_search", "Search for GIFs by query. Returns a list of Telegram document IDs (not file paths).", true, false, "query", "limit", (*request).media),
	spec("send_gif", "Send a GIF to a chat by Telegram GIF document ID (not a file path).", false, true, "chat_id gif_id", "topic_id silent", (*request).media),
	spec("list_photos", "Index the photos of any peer as text, without transferring any image.", true, false, "chat_id", "source limit", (*request).media),

	spec("list_contacts", "List all contacts in your Telegram account.", true, false, "", "", (*request).contacts),
	spec("search_contacts", "Search for contacts by name, username, or phone number.", true, false, "query", "", (*request).contacts),
	spec("get_contact_ids", "Get all contact IDs in your Telegram account.", true, false, "", "", (*request).contacts),
	spec("get_direct_chat_by_contact", "Find a direct chat with a specific contact by name, username, or phone.", true, false, "contact_query", "", (*request).contacts),
	spec("get_contact_chats", "List all chats involving a specific contact.", true, false, "contact_id", "", (*request).contacts, byContact),
	spec("get_last_interaction", "Get the most recent message with a contact.", true, false, "contact_id", "", (*request).contacts, byContact),
	spec("resolve_phone", "Resolve a phone number to the Telegram user who owns it, without adding a contact.", true, false, "phone", "", (*request).contacts, explicit),
	spec("add_contact", "Add a contact by username or by international phone number and first name.", false, true, "", "phone first_name last_name username", (*request).contacts),
	spec("delete_contact", "Delete a contact by user ID.", false, true, "user_id", "", (*request).contacts, byUser),
	spec("block_user", "Block a user by user ID.", false, true, "user_id", "", (*request).contacts, byUser),
	spec("unblock_user", "Unblock a user by user ID.", false, true, "user_id", "", (*request).contacts, byUser),
	spec("import_contacts", "Import a list of contacts. Each contact should be a dict with phone, first_name, last_name.", false, true, "contacts", "", (*request).contacts, schemaFrom("contacts", "import_list")),
	spec("export_contacts", "Export all contacts as a JSON string.", true, false, "", "", (*request).contacts),
	spec("get_blocked_users", "Get a list of blocked users.", true, false, "", "", (*request).contacts),
	spec("send_contact", "Send a contact to a chat.", false, true, "chat_id phone_number first_name", "last_name vcard topic_id silent", (*request).contacts),
	spec("set_contact_alias", "Remember what the user calls someone, so any tool taking a chat_id understands it.", false, false, "alias chat_id", "replace", (*request).contacts, resolving((*request).aliasTarget)),
	spec("list_contact_aliases", "List saved aliases and marked peer IDs for this account.", true, false, "", "", (*request).contacts),
	spec("delete_contact_alias", "Delete contact alias.", false, false, "alias", "", (*request).contacts),
	spec("create_group", "Create a new group or supergroup and add users.", false, true, "title user_ids", "", (*request).groups),
	spec("invite_to_group", "Invite users to a group or channel.", false, true, "group_id user_ids", "", (*request).groups, byGroup),
	spec("leave_chat", "Leave a group or channel by chat ID.", false, true, "chat_id", "", (*request).groups),
	spec("get_participants", "List participants in a group or channel with pagination.", true, false, "chat_id", "page page_size", (*request).groups, maxPageSize(200)),
	spec("create_channel", "Create a new channel or supergroup.", false, true, "title", "about megagroup", (*request).groups),
	spec("upgrade_group_to_supergroup", "Upgrade a basic group to a supergroup.", false, true, "chat_id", "", (*request).groups),
	spec("edit_chat_title", "Edit the title of a chat, group, or channel.", false, true, "chat_id title", "", (*request).groups),
	spec("edit_chat_photo", "Edit the photo of a chat, group, or channel. Requires a file path to an image.", false, true, "chat_id file_path", "", (*request).groups),
	spec("edit_chat_about", "Edit the description (About) of a chat, group, or channel.", false, true, "chat_id about", "", (*request).groups),
	spec("delete_chat_photo", "Delete the photo of a chat, group, or channel.", false, true, "chat_id", "", (*request).groups),
	spec("promote_admin", "Promote a member. Default grants broad admin rights except adding admins and anonymous mode.", false, true, "group_id user_id", "rights", (*request).groups, byGroup),
	spec("demote_admin", "Demote a user from admin in a group/channel.", false, true, "group_id user_id", "", (*request).groups, byGroup),
	spec("ban_user", "Ban a user from a group or channel.", false, true, "chat_id user_id", "", (*request).groups),
	spec("unban_user", "Unban a user from a group or channel.", false, true, "chat_id user_id", "", (*request).groups),
	spec("remove_user", "Remove a member. Channels require a temporary ban and an unban. Check errors.", false, true, "chat_id user_id", "", (*request).groups),
	spec("set_default_chat_permissions", "Set default member permissions for a group, supergroup, or channel.", false, true, "chat_id", "send_messages send_media send_stickers send_gifs send_games send_inline embed_links send_polls change_info invite_users pin_messages until_date", (*request).groups),
	spec("toggle_slow_mode", "Enable or disable slow mode for a supergroup.", false, true, "chat_id", "seconds", (*request).groups, maxSeconds(math.MaxInt32)),
	spec("edit_admin_rights", "Set admin rights. Default replace clears omitted rights. Use mode=patch to preserve them.", false, true, "chat_id user_id", "rank change_info post_messages edit_messages delete_messages ban_users invite_users pin_messages add_admins anonymous manage_call manage_topics other mode", (*request).groups),
	spec("get_admins", "Get all admins in a group or channel.", true, false, "chat_id", "", (*request).groups),
	spec("get_member_admin_status", "Get one member's role, rank and full admin-rights map in a supergroup or channel.", true, false, "chat_id user_id", "", (*request).groups),
	spec("get_banned_users", "Get all banned users in a group or channel.", true, false, "chat_id", "", (*request).groups),
	spec("get_invite_link", "Get an invite link. May create a new one if none exists.", false, false, "chat_id", "", (*request).groups),
	spec("join_chat_by_link", "Join a chat by invite link.", false, true, "link", "", (*request).groups),
	spec("export_chat_invite", "Export a chat invite link.", false, false, "chat_id", "", (*request).groups, as(gate.Read)),
	spec("import_chat_invite", "Import a chat invite by hash.", false, true, "hash", "", (*request).groups),
	spec("get_recent_actions", "Get recent admin actions (admin log) in a group or channel.", true, false, "chat_id", "", (*request).groups),
	spec("get_folder_limits", "Read effective Premium-aware folder, explicit-chat and pin limits from app config.", true, false, "", "", (*request).folders),
	spec("get_folder_snapshot", "Read complete folder definitions and order without chat content or access hashes.", true, false, "", "", (*request).folders),
	spec("update_folder", "Patch an existing PRIVATE folder by ID, preserving every omitted field.", false, true, "folder_id patch", "expected_revision", (*request).folders),
	spec("list_folders", "Get all dialog folders (filters) with their IDs, names, and emoji.", true, false, "", "", (*request).folders),
	spec("get_folder", "Get detailed information about a specific folder including all included chats.", true, false, "folder_id", "", (*request).folders),
	spec("create_folder", "Create a new dialog folder.", false, true, "title", "emoticon chat_ids contacts non_contacts groups broadcasts bots exclude_muted exclude_read exclude_archived", (*request).folders),
	spec("add_chat_to_folder", "Add a chat to an existing folder.", false, true, "folder_id chat_id", "pinned", (*request).folders),
	spec("remove_chat_from_folder", "Remove a chat from a folder.", false, true, "folder_id chat_id", "", (*request).folders),
	spec("delete_folder", "Delete a folder. Chats in the folder are preserved, only the folder is removed.", false, true, "folder_id", "", (*request).folders),
	spec("reorder_folders", "Change the order of folders in the folder list.", false, true, "folder_ids", "", (*request).folders),
	spec("get_chatlist_invite", "Preview a shared folder invite (t.me/addlist/<slug>) without joining it.", true, false, "link", "", (*request).folders),
	spec("update_profile", "Update your profile information (name, bio).", false, true, "", "first_name last_name about", (*request).profile),
	spec("set_profile_photo", "Set a new profile photo.", false, true, "file_path", "", (*request).profile),
	spec("delete_profile_photo", "Delete one of your profile photos.", false, true, "", "photo_id", (*request).profile),
	spec("get_privacy_settings", "Get your privacy settings for last seen status.", true, false, "", "", (*request).profile),
	spec("set_privacy_settings", "Add per-user exceptions to a privacy setting (last seen, phone, profile photo).", false, true, "key", "allow_users disallow_users", (*request).profile),
	spec("get_full_user", "Get the public user profile, biography and common chat count.", true, false, "username", "", (*request).profile, on(func(r *request) scalar { return namedUser(r.Username) })),
	spec("get_bot_info", "Get information about a bot by username.", true, false, "bot_username", "", (*request).profile, byBot),
	spec("set_bot_commands", "Set commands for the currently authenticated bot.", false, true, "bot_username commands", "", (*request).profile, byBot),
	spec("get_user_photos", "Get profile photos of a user.", true, false, "user_id", "limit", (*request).profile, byUser),
	spec("get_user_status", "Get the online status of a user.", true, false, "user_id", "", (*request).profile, byUser),

	spec("wait_for_events", "Read metadata after after_seq. Use -1 to start at the current cursor. Pass boot and last_seq on subsequent calls and reconcile gaps from history.", true, false, "", "chat_id after_seq boot timeout limit", (*request).eventTool, as(gate.Forum), needsEvents, maxLimit(500)),
	spec("get_messages_after", "Read messages chronologically after a chat-specific ID. Save next_after_id for the next call.", true, false, "chat_id", "after_id limit", (*request).eventTool, as(gate.Forum)),
	spec("get_messages_after_batch", "Pull bounded history after caller-owned, peer-specific message IDs.", true, false, "checkpoints", "limit_per_chat", (*request).eventTool, explicit),
	spec("wait_for_new_message", "List pending incoming chats without consuming them. Timeout is in seconds.", true, false, "", "timeout chat_id", (*request).eventTool, as(gate.Forum), needsEvents),
	spec("wait_for_settled_message", "Consume one incoming burst after settle_ms of silence. The JSONL feed shares this queue.", true, false, "", "settle_ms max_wait_ms chat_id", (*request).eventTool, as(gate.Forum), needsEvents),
	spec("enable_incoming_feed", "Write settled incoming metadata to a private JSONL file. This consumes bursts.", false, false, "", "settle_ms", (*request).eventTool, needsEvents),
	spec("disable_incoming_feed", "Disable the incoming event feed (stops writing to the feed file).", false, false, "", "", (*request).eventTool, needsEvents),
	spec("incoming_feed_status", "Incoming feed status.", true, false, "", "", (*request).eventTool, needsEvents),
	spec("list_communities", "List Telegram communities this account has joined.", true, false, "", "", (*request).communities),
	spec("get_community_chats", "Get community chats.", true, false, "community", "", (*request).communities),
	spec("get_channel_stats", "Get the statistics Telegram shows to admins of a channel or supergroup.", true, false, "chat_id", "graphs", (*request).stats),
	spec("get_message_stats", "Get message stats.", true, false, "chat_id message_id", "", (*request).stats),
	spec("get_quick_replies", "Get quick replies.", true, false, "", "", (*request).quick),
	spec("set_quick_reply", "Create or edit a single-message quick reply. Multi-message shortcuts cannot be overwritten.", false, true, "shortcut message", "parse_mode", (*request).quick),
	spec("get_custom_emoji_packs", "Browse installed or featured custom emoji packs, or search for emoji packs by query.", true, false, "", "query featured limit", (*request).emoji),
	spec("get_custom_emoji_pack", "Get custom emoji pack.", true, false, "pack", "", (*request).emoji),
	spec("preview_custom_emoji", "Preview or download a custom emoji by its Telegram document ID.", true, false, "document_id", "thumbnail save_path", (*request).emoji),
	spec("transcribe_voice", "Transcribe a voice message or video note (video circle) to text.", true, false, "chat_id message_id", "engine", (*request).transcribe),
	spec("open_photo", "View one photo of any peer at full resolution.", true, false, "chat_id", "photo_id message_id save_path", (*request).inspect),
	spec("get_photo_sheet", "View many photos of a peer as one labelled collage, for a single image cost.", true, false, "chat_id", "source limit columns", (*request).inspect),
	spec("view_video", "Extract up to 16 frames between start and end in seconds. Set transcribe=false to prevent audio transcription.", true, false, "chat_id message_id", "start end max_frames transcribe", (*request).inspect),
	spec("inspect_document", "Read UTF-8 text, display an image, or extract PDF text from the first 100 pages with a first-page image fallback.", true, false, "chat_id message_id", "", (*request).inspect),
	spec("prepare_upload", "Issue a private one-use PUT URL valid for one hour. Uploading does not send the file to Telegram.", false, false, "filename", "", (*request).transfer),
	spec("prepare_media_stream", "Issue a private one-use bearer for local POST /media/stream. Use a 512 KiB aligned byte offset. Never expose the token in chat.", true, false, "chat_id message_id", "offset", (*request).transfer, localOnly),
	spec("send_local_document", "Send an explicitly granted local MP4 once as an uncaptioned private document.", false, true, "chat_id sha256", "", (*request).transfer, as(gate.Read), localOnly),
}

type input struct {
	Account              string                     `json:"account,omitempty"`
	Archived             *bool                      `json:"archived,omitempty"`
	Big                  bool                       `json:"big,omitempty"`
	ButtonIndex          *int                       `json:"button_index,omitempty"`
	ButtonText           string                     `json:"button_text,omitempty"`
	Caption              string                     `json:"caption,omitempty"`
	Channel              scalar                     `json:"channel,omitempty"`
	ChatID               scalar                     `json:"chat_id,omitempty"`
	ChatIDs              []scalar                   `json:"chat_ids,omitempty"`
	ChatType             string                     `json:"chat_type,omitempty"`
	CheckOnly            bool                       `json:"check_only,omitempty"`
	CloseDate            string                     `json:"close_date,omitempty"`
	Closed               *bool                      `json:"closed,omitempty"`
	ContextSize          int                        `json:"context_size,omitempty"`
	Cursor               string                     `json:"cursor,omitempty"`
	CustomEmojis         []customEmoji              `json:"custom_emojis,omitempty"`
	DropAuthor           bool                       `json:"drop_author,omitempty"`
	DropMediaCaptions    bool                       `json:"drop_media_captions,omitempty"`
	DryRun               bool                       `json:"dry_run,omitempty"`
	Emoji                string                     `json:"emoji,omitempty"`
	ExpandAlbum          *bool                      `json:"expand_album,omitempty"`
	FileName             string                     `json:"file_name,omitempty"`
	FilePath             string                     `json:"file_path,omitempty"`
	FilePaths            []string                   `json:"file_paths,omitempty"`
	ForceDocument        bool                       `json:"force_document,omitempty"`
	FormatDate           string                     `json:"format_date,omitempty"`
	FromChatID           scalar                     `json:"from_chat_id,omitempty"`
	FromDate             string                     `json:"from_date,omitempty"`
	GifID                scalar                     `json:"gif_id,omitempty"`
	Hidden               *bool                      `json:"hidden,omitempty"`
	IconColor            int                        `json:"icon_color,omitempty"`
	IconEmojiID          scalar                     `json:"icon_emoji_id,omitempty"`
	IncludeLastMessage   *bool                      `json:"include_last_message,omitempty"`
	IncludeMediaMetadata *bool                      `json:"include_media_metadata,omitempty"`
	IncludeMetadata      bool                       `json:"include_metadata,omitempty"`
	Limit                int                        `json:"limit,omitempty"`
	MaxID                int64                      `json:"max_id,omitempty"`
	MediaID              scalar                     `json:"media_id,omitempty"`
	Message              string                     `json:"message,omitempty"`
	MessageID            int                        `json:"message_id,omitempty"`
	MessageIDs           []int                      `json:"message_ids,omitempty"`
	MultipleChoice       bool                       `json:"multiple_choice,omitempty"`
	NewText              string                     `json:"new_text,omitempty"`
	NoWebpage            bool                       `json:"no_webpage,omitempty"`
	Notify               bool                       `json:"notify,omitempty"`
	OffsetDate           string                     `json:"offset_date,omitempty"`
	OffsetID             int                        `json:"offset_id,omitempty"`
	OffsetTopic          int                        `json:"offset_topic,omitempty"`
	OptionIndices        []int                      `json:"option_indices,omitempty"`
	Options              []pollOption               `json:"options,omitempty"`
	OutputPath           string                     `json:"output_path,omitempty"`
	Page                 int                        `json:"page,omitempty"`
	PageSize             int                        `json:"page_size,omitempty"`
	ParseMode            string                     `json:"parse_mode,omitempty"`
	PublicVotes          *bool                      `json:"public_votes,omitempty"`
	Query                string                     `json:"query,omitempty"`
	QueryID              scalar                     `json:"query_id,omitempty"`
	Question             string                     `json:"question,omitempty"`
	QuizMode             bool                       `json:"quiz_mode,omitempty"`
	ReplyTo              int                        `json:"reply_to,omitempty"`
	ReplyToMsgID         int                        `json:"reply_to_msg_id,omitempty"`
	Resume               *bool                      `json:"resume,omitempty"`
	Revoke               *bool                      `json:"revoke,omitempty"`
	ScheduleDate         scalar                     `json:"schedule_date,omitempty"`
	SearchQuery          string                     `json:"search_query,omitempty"`
	Seconds              float64                    `json:"seconds,omitempty"`
	SendAs               scalar                     `json:"send_as,omitempty"`
	Silent               bool                       `json:"silent,omitempty"`
	Source               string                     `json:"source,omitempty"`
	Tabs                 *bool                      `json:"tabs,omitempty"`
	Text                 string                     `json:"text,omitempty"`
	Thread               bool                       `json:"thread,omitempty"`
	Title                string                     `json:"title,omitempty"`
	ToChatID             scalar                     `json:"to_chat_id,omitempty"`
	ToDate               string                     `json:"to_date,omitempty"`
	TopicID              int                        `json:"topic_id,omitempty"`
	UnmutedOnly          bool                       `json:"unmuted_only,omitempty"`
	UnreadOnly           bool                       `json:"unread_only,omitempty"`
	UserID               scalar                     `json:"user_id,omitempty"`
	Username             scalar                     `json:"username,omitempty"`
	WithAbout            bool                       `json:"with_about,omitempty"`
	About                *string                    `json:"about,omitempty"`
	AddAdmins            *bool                      `json:"add_admins,omitempty"`
	Alias                string                     `json:"alias,omitempty"`
	AllowUsers           []scalar                   `json:"allow_users,omitempty"`
	Anonymous            *bool                      `json:"anonymous,omitempty"`
	BanUsers             *bool                      `json:"ban_users,omitempty"`
	BotUsername          string                     `json:"bot_username,omitempty"`
	Bots                 bool                       `json:"bots,omitempty"`
	Broadcasts           bool                       `json:"broadcasts,omitempty"`
	ChangeInfo           *bool                      `json:"change_info,omitempty"`
	Commands             []command                  `json:"commands,omitempty"`
	ContactID            scalar                     `json:"contact_id,omitempty"`
	ContactQuery         string                     `json:"contact_query,omitempty"`
	Contacts             bool                       `json:"contacts,omitempty"`
	DeleteMessages       *bool                      `json:"delete_messages,omitempty"`
	DisallowUsers        []scalar                   `json:"disallow_users,omitempty"`
	EditMessages         *bool                      `json:"edit_messages,omitempty"`
	EmbedLinks           *bool                      `json:"embed_links,omitempty"`
	Emoticon             string                     `json:"emoticon,omitempty"`
	ExcludeArchived      *bool                      `json:"exclude_archived,omitempty"`
	ExcludeMuted         bool                       `json:"exclude_muted,omitempty"`
	ExcludeRead          bool                       `json:"exclude_read,omitempty"`
	ExpectedRevision     string                     `json:"expected_revision,omitempty"`
	FirstName            *string                    `json:"first_name,omitempty"`
	FolderID             int                        `json:"folder_id,omitempty"`
	FolderIDs            []int                      `json:"folder_ids,omitempty"`
	GroupID              scalar                     `json:"group_id,omitempty"`
	Groups               bool                       `json:"groups,omitempty"`
	Hash                 string                     `json:"hash,omitempty"`
	InviteUsers          *bool                      `json:"invite_users,omitempty"`
	Key                  string                     `json:"key,omitempty"`
	LastName             *string                    `json:"last_name,omitempty"`
	Link                 string                     `json:"link,omitempty"`
	ManageCall           *bool                      `json:"manage_call,omitempty"`
	ManageTopics         *bool                      `json:"manage_topics,omitempty"`
	Megagroup            bool                       `json:"megagroup,omitempty"`
	Mode                 string                     `json:"mode,omitempty"`
	NonContacts          bool                       `json:"non_contacts,omitempty"`
	Other                *bool                      `json:"other,omitempty"`
	Patch                map[string]json.RawMessage `json:"patch,omitempty"`
	Phone                string                     `json:"phone,omitempty"`
	PhoneNumber          string                     `json:"phone_number,omitempty"`
	PhotoID              scalar                     `json:"photo_id,omitempty"`
	PinMessages          *bool                      `json:"pin_messages,omitempty"`
	Pinned               bool                       `json:"pinned,omitempty"`
	PostMessages         *bool                      `json:"post_messages,omitempty"`
	Rank                 *string                    `json:"rank,omitempty"`
	Replace              bool                       `json:"replace,omitempty"`
	Rights               map[string]bool            `json:"rights,omitempty"`
	SendGames            *bool                      `json:"send_games,omitempty"`
	SendGifs             *bool                      `json:"send_gifs,omitempty"`
	SendInline           *bool                      `json:"send_inline,omitempty"`
	SendMedia            *bool                      `json:"send_media,omitempty"`
	SendMessages         *bool                      `json:"send_messages,omitempty"`
	SendPolls            *bool                      `json:"send_polls,omitempty"`
	SendStickers         *bool                      `json:"send_stickers,omitempty"`
	UntilDate            int                        `json:"until_date,omitempty"`
	UserIDs              []scalar                   `json:"user_ids,omitempty"`
	Vcard                string                     `json:"vcard,omitempty"`
	ImportList           []contactInput             `json:"import_list,omitempty"`
	AfterID              *int                       `json:"after_id,omitempty"`
	AfterSeq             int64                      `json:"after_seq,omitempty"`
	Boot                 string                     `json:"boot,omitempty"`
	Checkpoints          []checkpoint               `json:"checkpoints,omitempty"`
	Columns              int                        `json:"columns,omitempty"`
	Community            scalar                     `json:"community,omitempty"`
	DocumentID           scalar                     `json:"document_id,omitempty"`
	End                  *float64                   `json:"end,omitempty"`
	Engine               string                     `json:"engine,omitempty"`
	Featured             bool                       `json:"featured,omitempty"`
	Filename             string                     `json:"filename,omitempty"`
	Graphs               []string                   `json:"graphs,omitempty"`
	LimitPerChat         int                        `json:"limit_per_chat,omitempty"`
	MaxFrames            int                        `json:"max_frames,omitempty"`
	MaxWaitMS            int                        `json:"max_wait_ms,omitempty"`
	Offset               int64                      `json:"offset,omitempty"`
	Pack                 string                     `json:"pack,omitempty"`
	SavePath             string                     `json:"save_path,omitempty"`
	SettleMS             int                        `json:"settle_ms,omitempty"`
	SHA256               string                     `json:"sha256,omitempty"`
	Shortcut             string                     `json:"shortcut,omitempty"`
	Start                float64                    `json:"start,omitempty"`
	Thumbnail            *bool                      `json:"thumbnail,omitempty"`
	Timeout              *float64                   `json:"timeout,omitempty"`
	Transcribe           *bool                      `json:"transcribe,omitempty"`
}
