package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const groupID = "-1000000000012"

func phaseTwoAccount(t *testing.T, invoke telegram.InvokeFunc) *account {
	t.Helper()
	t.Setenv("TELEGRAM_ALIASES_FILE", filepath.Join(t.TempDir(), "aliases.json"))
	a := testAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		if e := in.Encode(&bin.Buffer{}); e != nil {
			t.Errorf("%T: %v", in, e)
			return e
		}
		return invoke(ctx, in, out)
	})
	a.userID = 15
	a.self = func(context.Context) (*tg.User, error) { return &tg.User{Self: true, ID: a.userID}, nil }
	if e := a.peers.Apply(t.Context(), nil, []tg.ChatClass{&tg.Channel{ID: 12, Megagroup: true, AccessHash: 123}, &tg.Chat{ID: 18}}); e != nil {
		t.Fatal(e)
	}
	return a
}

func TestAliasScope(t *testing.T) {
	a := phaseTwoAccount(t, func(context.Context, bin.Encoder, bin.Decoder) error { t.Error("unexpected RPC"); return denied })
	in := input{Alias: "Chị   Trang BA", ChatID: "42"}
	if _, e := runTool(t, a, "set_contact_alias", in); e != nil {
		t.Fatal(e)
	}
	st, e := os.Stat(os.Getenv("TELEGRAM_ALIASES_FILE"))
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, e)
	}
	id := input{ChatID: "chị trang ba"}
	if got, e := runTool(t, a, "get_chat", id); e != nil || !strings.Contains(got, "Alice") {
		t.Fatal(got, e)
	}
	in.ChatID = "99"
	if _, e := runTool(t, a, "set_contact_alias", in); e == nil {
		t.Fatal("accidental reassignment")
	}
	a.policy.block, _ = parseChats("42", false)
	if _, e := runTool(t, a, "get_chat", id); e == nil {
		t.Fatal("blocked alias")
	}
	if got, e := runTool(t, a, "list_contact_aliases", input{}); e != nil || got != "{}" {
		t.Fatal(got, e)
	}
	a.policy.block = nil
	a.userID = 16
	if _, e := runTool(t, a, "get_chat", id); e == nil {
		t.Fatal("different account")
	}
	a.userID = 15
	if _, e := runTool(t, a, "delete_contact_alias", input{Alias: in.Alias}); e != nil {
		t.Fatal(e)
	}
	if _, e := runTool(t, a, "get_chat", id); e == nil {
		t.Fatal("deleted alias")
	}
}

func TestPhoneLimits(t *testing.T) {
	t.Setenv("TELEGRAM_RESOLVE_PHONE_STATE_FILE", filepath.Join(t.TempDir(), "quota.json"))
	t.Setenv("TELEGRAM_RESOLVE_PHONE_MAX_PER_DAY", "1")
	calls := 0
	a := phaseTwoAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		calls++
		req, ok := in.(*tg.ContactsResolvePhoneRequest)
		if !ok || req.Phone != "12025550120" {
			return invalid
		}
		out.(*tg.ContactsResolvedPeer).Peer = &tg.PeerUser{UserID: 42}
		return nil
	})
	for _, v := range []string{"2025550120", "+00000000", "+1234"} {
		if _, e := runTool(t, a, "resolve_phone", input{Phone: v}); e == nil {
			t.Fatal(v)
		}
	}
	in := input{Phone: "+1 (202) 555-0120"}
	if got, e := runTool(t, a, "resolve_phone", in); e != nil || !strings.Contains(got, "Alice") {
		t.Fatal(got, e)
	}
	if _, e := runTool(t, a, "resolve_phone", in); e == nil || calls != 1 {
		t.Fatal(calls, e)
	}
}

func TestFolderRevision(t *testing.T) {
	reads, writes := 0, 0
	changed := false
	a := phaseTwoAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := in.(type) {
		case *tg.MessagesGetDialogFiltersRequest:
			reads++
			f := &tg.DialogFilter{ID: 2, Title: tg.TextWithEntities{Text: "Work"}, Contacts: true, ExcludeMuted: true, IncludePeers: []tg.InputPeerClass{&tg.InputPeerUser{UserID: 42, AccessHash: 987654321}}}
			f.SetColor(0)
			f.SetFlags()
			if changed && reads == 2 {
				f.Title.Text = "Other"
			}
			out.(*tg.MessagesDialogFilters).Filters = []tg.DialogFilterClass{&tg.DialogFilterDefault{}, f, &tg.DialogFilterChatlist{ID: 3}}
		case *tg.MessagesUpdateDialogFilterRequest:
			writes++
			f := v.Filter.(*tg.DialogFilter)
			if f.Title.Text != "Team" || f.ExcludeMuted || f.Flags.Has(11) || !f.Contacts || len(f.IncludePeers) != 1 || !f.Flags.Has(27) {
				t.Errorf("fields lost or stale flags: %+v", f)
			}
			out.(*tg.BoolBox).Bool = &tg.BoolTrue{}
		default:
			return invalid
		}
		return nil
	})
	got, e := runTool(t, a, "get_folder", input{FolderID: 2})
	if e != nil || strings.Contains(got, "987654321") {
		t.Fatal(got, e)
	}
	var snapshot struct {
		Revision string `json:"revision"`
	}
	if e = json.Unmarshal([]byte(got), &snapshot); e != nil || snapshot.Revision == "" {
		t.Fatal(got, e)
	}
	in := input{FolderID: 2, ExpectedRevision: "stale", Patch: map[string]json.RawMessage{"exclude_muted": []byte("false"), "title": []byte(`"Team"`)}}
	if _, e = runTool(t, a, "update_folder", in); e == nil || writes != 0 {
		t.Fatal("stale", e)
	}
	in.ExpectedRevision = snapshot.Revision
	reads = 0
	changed = true
	if _, e = runTool(t, a, "update_folder", in); e == nil || writes != 0 {
		t.Fatal("concurrent", e)
	}
	changed = false
	if _, e = runTool(t, a, "update_folder", in); e != nil || writes != 1 {
		t.Fatal(writes, e)
	}
	for _, id := range []int{0, 1, 3} {
		if _, e = runTool(t, a, "delete_folder", input{FolderID: id}); e == nil {
			t.Fatal(id)
		}
	}
	for _, v := range []string{`{"color":7}`, `{"title":"😀😀😀😀😀😀a"}`, `{"unrecognized":true}`, `{"exclude_chat_ids":[42]}`, `{"include_chat_ids":[42,42]}`} {
		in = input{}
		if e = json.Unmarshal([]byte(`{"folder_id":2,"patch":`+v+`}`), &in); e != nil {
			t.Fatal(e)
		}
		if _, e = runTool(t, a, "update_folder", in); e == nil || writes != 1 {
			t.Fatal(v, writes, e)
		}
	}
}

func TestKeepPrivacyRules(t *testing.T) {
	writes := 0
	a := phaseTwoAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := in.(type) {
		case *tg.AccountGetPrivacyRequest:
			rules := out.(*tg.AccountPrivacyRules)
			rules.Users = []tg.UserClass{&tg.User{ID: 42}, &tg.User{ID: 99}}
			rules.Rules = []tg.PrivacyRuleClass{&tg.PrivacyValueAllowUsers{Users: []int64{42, 99}}, &tg.PrivacyValueDisallowChatParticipants{Chats: []int64{11}}, &tg.PrivacyValueAllowContacts{}}
		case *tg.AccountSetPrivacyRequest:
			writes++
			if len(v.Rules) != 4 {
				return invalid
			}
			if v.Rules[0].(*tg.InputPrivacyValueAllowUsers).Users[0].(*tg.InputUser).UserID != 42 || v.Rules[1].(*tg.InputPrivacyValueDisallowUsers).Users[0].(*tg.InputUser).UserID != 99 || v.Rules[2].(*tg.InputPrivacyValueDisallowChatParticipants).Chats[0] != 11 {
				return invalid
			}
			if _, ok := v.Rules[3].(*tg.InputPrivacyValueAllowContacts); !ok {
				return invalid
			}
		default:
			return invalid
		}
		return nil
	})
	if _, e := runTool(t, a, "set_privacy_settings", input{Key: "phone", AllowUsers: []scalar{"99"}, DisallowUsers: []scalar{"99"}}); e != nil || writes != 1 {
		t.Fatal(writes, e)
	}
	if _, e := runTool(t, a, "set_privacy_settings", input{Key: "phone", AllowUsers: []scalar{"me"}}); e == nil || writes != 1 {
		t.Fatal(writes, e)
	}
}

func TestAdminPatchAndRemoval(t *testing.T) {
	admin := &tg.ChannelParticipantAdmin{UserID: 42, Rank: "Moderator", AdminRights: tg.ChatAdminRights{BanUsers: true, InviteUsers: true, PostStories: true}}
	admin.AdminRights.SetFlags()
	var participant tg.ChannelParticipantClass = admin
	bans := 0
	a := phaseTwoAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := in.(type) {
		case *tg.ChannelsGetParticipantRequest:
			out.(*tg.ChannelsChannelParticipant).Participant = participant
			return nil
		case *tg.ChannelsEditAdminRequest:
			if v.AdminRights.BanUsers || v.AdminRights.Flags.Has(4) || !v.AdminRights.InviteUsers || !v.AdminRights.PostStories || v.Rank != "Moderator" {
				return invalid
			}
		case *tg.ChannelsEditBannedRequest:
			bans++
			if !v.BannedRights.ViewMessages {
				return errors.New("server error")
			}
		default:
			return invalid
		}
		out.(*tg.UpdatesBox).Updates = &tg.Updates{}
		return nil
	})
	in := input{ChatID: groupID, UserID: "42", Mode: "patch", BanUsers: new(false)}
	if _, e := runTool(t, a, "edit_admin_rights", in); e != nil {
		t.Fatal(e)
	}
	participant = &tg.ChannelParticipantBanned{Left: true}
	if _, e := runTool(t, a, "remove_user", in); e == nil || bans != 0 {
		t.Fatal(bans, e)
	}
	participant = &tg.ChannelParticipant{UserID: 42}
	if _, e := runTool(t, a, "remove_user", in); e == nil || !strings.Contains(e.Error(), "unban_user") || bans != 2 {
		t.Fatal(bans, e)
	}
}

func TestPhaseTwoMCP(t *testing.T) {
	a := phaseTwoAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := in.(type) {
		case *tg.ContactsImportContactsRequest:
			if len(v.Contacts) != 1 || v.Contacts[0].FirstName != "Sample" {
				return invalid
			}
		case *tg.MessagesGetDialogFiltersRequest:
		case *tg.MessagesUpdateDialogFilterRequest:
			if !v.Filter.(*tg.DialogFilter).Contacts {
				return invalid
			}
			out.(*tg.BoolBox).Bool = &tg.BoolTrue{}
		case *tg.AccountUpdateProfileRequest:
			if last, set := v.GetLastName(); !set || last != "" {
				return invalid
			}
			if _, set := v.GetFirstName(); set {
				return invalid
			}
			out.(*tg.UserBox).User = &tg.User{ID: 15}
		default:
			return fmt.Errorf("unexpected %T", in)
		}
		return nil
	})
	active, _ := exposed("all", registry)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ct, st := mcp.NewInMemoryTransports()
	ss, e := server([]*account{a}, active, time.Second).Connect(ctx, st, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	cs, e := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	for _, tc := range []struct {
		name  string
		args  object
		valid bool
	}{
		{"import_contacts", object{"contacts": []object{{"first_name": "Sample", "phone": "+12025550120"}}}, true},
		{"import_contacts", object{"contacts": true}, false},
		{"create_folder", object{"title": "Work", "contacts": true}, true},
		{"create_folder", object{"title": "Work", "contacts": []object{}}, false},
		{"update_profile", object{"last_name": ""}, true},
		{"edit_admin_rights", object{"user_id": 42, "chat_id": groupID, "mode": "replace"}, false},
	} {
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		if (err == nil && !res.IsError) != tc.valid {
			t.Fatalf("%s %v %+v", tc.name, err, res)
		}
	}
}

func TestPhaseTwoRequests(t *testing.T) {
	var called string
	user := &tg.User{ID: 42, FirstName: "Alice", AccessHash: 11}
	users := []tg.UserClass{user}
	a := phaseTwoAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		called = fmt.Sprintf("%T", in)
		switch v := out.(type) {
		case *tg.BoolBox:
			v.Bool = &tg.BoolTrue{}
		case *tg.UpdatesBox:
			v.Updates = &tg.Updates{}
		case *tg.MessagesInvitedUsers:
			v.Updates = &tg.Updates{}
		case *tg.ContactsContactsBox:
			v.Contacts = &tg.ContactsContacts{Users: users}
		case *tg.ContactsFound:
			v.Users = users
		case *tg.ContactsBlockedBox:
			v.Blocked = &tg.ContactsBlocked{Users: users}
		case *tg.MessagesPeerDialogs:
			v.Dialogs = []tg.DialogClass{&tg.Dialog{Peer: &tg.PeerUser{UserID: 42}}}
		case *tg.MessagesChatsBox:
			v.Chats = &tg.MessagesChats{}
		case *tg.MessagesMessagesBox:
			v.Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{message(71, 42)}}
		case *tg.ChannelsChannelParticipantsBox:
			v.ChannelParticipants = &tg.ChannelsChannelParticipants{Users: users, Participants: []tg.ChannelParticipantClass{&tg.ChannelParticipantAdmin{UserID: 42}}, Count: 1}
		case *tg.ChannelsChannelParticipant:
			v.Participant = &tg.ChannelParticipantAdmin{UserID: 42}
			v.Users = users
		case *tg.ChannelsAdminLogResults:
			v.Events = []tg.ChannelAdminLogEvent{{ID: 123, UserID: 42, Action: &tg.ChannelAdminLogEventActionParticipantJoin{}}}
		case *tg.ExportedChatInviteBox:
			v.ExportedChatInvite = &tg.ChatInviteExported{Link: "https://t.me/+test"}
		case *tg.ChatInviteBox:
			v.ChatInvite = &tg.ChatInvite{}
		case *tg.MessagesChatInviteJoinResultBox:
			v.ChatInviteJoinResult = &tg.MessagesChatInviteJoinResultOk{Updates: &tg.Updates{}}
		case *tg.HelpAppConfigBox:
			v.AppConfig = &tg.HelpAppConfig{Config: &tg.JSONObject{Value: []tg.JSONObjectValue{{Key: "dialog_filters_limit_default", Value: &tg.JSONNumber{Value: 5}}}}}
		case *tg.MessagesDialogFilters:
			v.Filters = []tg.DialogFilterClass{&tg.DialogFilterDefault{}, &tg.DialogFilter{ID: 2, Title: tg.TextWithEntities{Text: "Team"}, Contacts: true, IncludePeers: []tg.InputPeerClass{&tg.InputPeerUser{UserID: 42, AccessHash: 11}}}}
		case *tg.ChatlistsChatlistInviteBox:
			v.ChatlistInvite = &tg.ChatlistsChatlistInvite{Users: users}
		case *tg.UserClassVector:
			v.Elems = users
		case *tg.AccountPrivacyRules:
			v.Rules = []tg.PrivacyRuleClass{&tg.PrivacyValueAllowContacts{}}
		case *tg.UsersUserFull:
			v.FullUser = tg.UserFull{ID: 42, About: "Biography"}
			v.Users = users
		case *tg.PhotosPhotosBox:
			v.Photos = &tg.PhotosPhotos{Photos: []tg.PhotoClass{&tg.Photo{ID: 9007199254740993, AccessHash: 11}}}
		case *tg.LongVector:
			v.Elems = []int64{9007199254740993}
		case *tg.PhotosPhoto:
			v.Photo = &tg.Photo{ID: 55}
		default:
			return fmt.Errorf("unexpected %T", in)
		}
		return nil
	})
	a.client = telegram.NewClient(1, "test", telegram.Options{Middlewares: []telegram.Middleware{telegram.MiddlewareFunc(func(tg.Invoker) telegram.InvokeFunc {
		return func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
			if _, ok := in.(*tg.UploadSaveFilePartRequest); !ok {
				return invalid
			}
			out.(*tg.BoolBox).Bool = &tg.BoolTrue{}
			return nil
		}
	})}})
	defer a.client.Close()
	if e := os.WriteFile(filepath.Join(a.files.roots[0], "image.png"), []byte("\x89PNG\r\n\x1a\ncontent"), 0600); e != nil {
		t.Fatal(e)
	}
	chat := input{ChatID: groupID}
	member := input{ChatID: groupID, UserID: "42"}
	admin := input{GroupID: groupID, UserID: "42"}
	for _, tc := range []struct {
		name, rpc string
		args      input
	}{
		{"list_contacts", "ContactsGetContacts", input{}},
		{"get_contact_ids", "ContactsGetContacts", input{}},
		{"export_contacts", "ContactsGetContacts", input{}},
		{"get_blocked_users", "ContactsGetBlocked", input{}},
		{"search_contacts", "ContactsSearch", input{Query: "Alice"}},
		{"get_direct_chat_by_contact", "MessagesGetPeerDialogs", input{ContactQuery: "Alice"}},
		{"get_contact_chats", "MessagesGetPeerDialogs", input{ContactID: "42"}},
		{"get_last_interaction", "MessagesGetHistory", input{ContactID: "42"}},
		{"add_contact", "ContactsAddContact", input{Username: "42"}},
		{"delete_contact", "ContactsDeleteContacts", input{UserID: "42"}},
		{"block_user", "ContactsBlock", input{UserID: "42"}},
		{"unblock_user", "ContactsUnblock", input{UserID: "42"}},
		{"send_contact", "MessagesSendMedia", input{ChatID: "99", FirstName: new("Alice"), PhoneNumber: "+12025550120"}},
		{"create_group", "MessagesCreateChat", input{Title: "Team", UserIDs: []scalar{"42"}}},
		{"invite_to_group", "ChannelsInviteToChannel", input{GroupID: groupID, UserIDs: []scalar{"42"}}},
		{"invite_to_group", "MessagesAddChatUser", input{GroupID: "-18", UserIDs: []scalar{"42"}}},
		{"leave_chat", "ChannelsLeaveChannel", chat},
		{"leave_chat", "MessagesDeleteChatUser", input{ChatID: "-18"}},
		{"get_participants", "ChannelsGetParticipants", chat},
		{"create_channel", "ChannelsCreateChannel", input{Title: "Work"}},
		{"upgrade_group_to_supergroup", "MessagesMigrateChat", input{ChatID: "-18"}},
		{"edit_chat_title", "ChannelsEditTitle", input{ChatID: groupID, Title: "Team"}},
		{"edit_chat_photo", "ChannelsEditPhoto", input{ChatID: groupID, FilePath: "image.png"}},
		{"edit_chat_about", "MessagesEditChatAbout", input{ChatID: groupID, About: new("")}},
		{"delete_chat_photo", "ChannelsEditPhoto", chat},
		{"promote_admin", "ChannelsEditAdmin", admin},
		{"demote_admin", "ChannelsEditAdmin", admin},
		{"ban_user", "ChannelsEditBanned", member},
		{"unban_user", "ChannelsEditBanned", member},
		{"set_default_chat_permissions", "MessagesEditChatDefaultBannedRights", chat},
		{"toggle_slow_mode", "ChannelsToggleSlowMode", input{ChatID: groupID, Seconds: 300}},
		{"get_admins", "ChannelsGetParticipants", chat},
		{"get_banned_users", "ChannelsGetParticipants", chat},
		{"get_member_admin_status", "ChannelsGetParticipant", member},
		{"get_recent_actions", "ChannelsGetAdminLog", chat},
		{"export_chat_invite", "MessagesExportChatInvite", chat},
		{"join_chat_by_link", "MessagesImportChatInvite", input{Link: "https://t.me/+test"}},
		{"import_chat_invite", "MessagesImportChatInvite", input{Hash: "test"}},
		{"get_folder_limits", "HelpGetAppConfig", input{}},
		{"get_folder_snapshot", "MessagesGetDialogFilters", input{}},
		{"list_folders", "MessagesGetDialogFilters", input{}},
		{"add_chat_to_folder", "MessagesUpdateDialogFilter", input{FolderID: 2, ChatID: "99", Pinned: true}},
		{"remove_chat_from_folder", "MessagesUpdateDialogFilter", input{FolderID: 2, ChatID: "42"}},
		{"delete_folder", "MessagesUpdateDialogFilter", input{FolderID: 2}},
		{"reorder_folders", "MessagesUpdateDialogFiltersOrder", input{FolderIDs: []int{2}}},
		{"get_chatlist_invite", "ChatlistsCheckChatlistInvite", input{Link: "https://t.me/addlist/demo"}},
		{"get_full_user", "UsersGetFullUser", input{Username: "42"}},
		{"get_user_status", "UsersGetUsers", input{UserID: "42"}},
		{"get_user_photos", "PhotosGetUserPhotos", input{UserID: "42"}},
		{"get_privacy_settings", "AccountGetPrivacy", input{}},
		{"set_profile_photo", "PhotosUploadProfilePhoto", input{FilePath: "image.png"}},
		{"delete_profile_photo", "PhotosDeletePhotos", input{PhotoID: "9007199254740993"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called = ""
			got, e := runTool(t, a, tc.name, tc.args)
			if e != nil || called != "*tg."+tc.rpc+"Request" {
				t.Fatalf("last RPC %s, %s %v", called, got, e)
			}
		})
	}
}

func TestBotAndInvite(t *testing.T) {
	bot := &tg.User{ID: 421, Username: "example_bot", Bot: true}
	bot.SetFlags()
	writes := 0
	a := phaseTwoAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := out.(type) {
		case *tg.ContactsResolvedPeer:
			v.Users = []tg.UserClass{bot}
			v.Peer = &tg.PeerUser{UserID: bot.ID}
		case *tg.UsersUserFull:
			v.FullUser.ID = bot.ID
			v.FullUser.SetBotInfo(tg.BotInfo{Commands: []tg.BotCommand{{Command: "help", Description: "Show help"}}})
			v.Users = []tg.UserClass{bot}
		case *tg.MessagesChatFull:
			v.FullChat = &tg.ChannelFull{ID: 12, ExportedInvite: &tg.ChatInviteExported{Link: "https://t.me/+example"}}
		case *tg.BoolBox:
			req, ok := in.(*tg.BotsSetBotCommandsRequest)
			if !ok || len(req.Commands) != 1 || req.Commands[0].Command != "help" {
				return invalid
			}
			writes++
			v.Bool = &tg.BoolTrue{}
		default:
			return fmt.Errorf("unexpected %T", in)
		}
		return nil
	})
	if got, e := runTool(t, a, "get_invite_link", input{ChatID: groupID}); e != nil || got != "https://t.me/+example" {
		t.Fatal(got, e)
	}
	in := input{BotUsername: "example_bot", Commands: []command{{Command: "help", Description: "Show help"}}}
	if got, e := runTool(t, a, "get_bot_info", in); e != nil || !strings.Contains(got, "Show help") {
		t.Fatal(got, e)
	}
	if _, e := runTool(t, a, "set_bot_commands", in); e == nil || writes != 0 {
		t.Fatal(e, writes)
	}
	a.self = func(context.Context) (*tg.User, error) { return bot, nil }
	if _, e := runTool(t, a, "set_bot_commands", in); e != nil || writes != 1 {
		t.Fatal(e, writes)
	}
}
