package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duongbui234/telegram-mcp-go/internal/config"
	"github.com/duongbui234/telegram-mcp-go/internal/files"
	"github.com/duongbui234/telegram-mcp-go/internal/gate"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// testAccount is a signed-in account (user 15) whose Telegram calls go to
// invoke. It knows users 42 (Alice) and 99 (Bob), supergroup 12 and group 18,
// and can upload, download and stream files inside a temporary directory.
func testAccount(t *testing.T, invoke telegram.InvokeFunc) *account {
	t.Helper()
	checked := telegram.InvokeFunc(func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		if e := in.Encode(&bin.Buffer{}); e != nil {
			t.Errorf("%T: %v", in, e)
			return e
		}
		return invoke(ctx, in, out)
	})
	state := t.TempDir()
	cfg := config.Config{AliasesFile: filepath.Join(state, "aliases.json"), PhoneQuotaFile: filepath.Join(state, "quota.json")}
	a := newAccount("demo", 15, checked, cfg, gate.Policy{}, files.Fixed(t.TempDir()))
	a.self = func(context.Context) (*tg.User, error) { return &tg.User{Self: true, ID: a.userID}, nil }
	a.transfers = new(transfers)
	a.client = telegram.NewClient(1, "test", telegram.Options{FileDCRegularOnly: true, Middlewares: []telegram.Middleware{telegram.MiddlewareFunc(func(tg.Invoker) telegram.InvokeFunc { return checked })}})
	t.Cleanup(func() { a.client.Close() })
	users := []tg.UserClass{&tg.User{ID: 42, FirstName: "Alice", AccessHash: 1}, &tg.User{ID: 99, FirstName: "Bob", AccessHash: 2}}
	chats := []tg.ChatClass{&tg.Channel{ID: 12, Megagroup: true, AccessHash: 123}, &tg.Chat{ID: 18}}
	if err := a.peers.Apply(t.Context(), users, chats); err != nil {
		t.Fatal(err)
	}
	return a
}

func chatPolicy(t *testing.T, allow, block string) gate.Policy {
	t.Helper()
	p, err := gate.Parse(allow, block, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func runTool(t *testing.T, a *account, name string, in input) (string, error) {
	t.Helper()
	for _, v := range registry {
		if v.name == name {
			return v.call(t.Context(), []*account{a}, in, nil, nil)
		}
	}
	t.Fatal(name)
	return "", nil
}

func message(id int, user int64) *tg.Message {
	return &tg.Message{ID: id, Message: fmt.Sprintf("text-%d", id), PeerID: &tg.PeerUser{UserID: user}, Date: 1730000000}
}

func TestCatalog(t *testing.T) {
	t.Parallel()
	active, e := exposed("all", registry)
	if e != nil || len(active) != 167 {
		t.Fatal(len(active), e)
	}
	only, e := exposed("read-only+save_draft", registry)
	if e != nil || only["send_message"] || only["download_media"] || !only["save_draft"] || !only["get_messages"] {
		t.Fatal(only, e)
	}
	a := testAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := in.(type) {
		case *tg.MessagesGetHistoryRequest:
			if v.AddOffset != 5 || v.Limit != 5 {
				return errors.New("pagination")
			}
			out.(*tg.MessagesMessagesBox).Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{message(21, 42)}}
		case *tg.MessagesSendMessageRequest:
			if v.Peer.(*tg.InputPeerUser).UserID != 42 || !v.Silent || v.Message != "hi" || len(v.Entities) != 1 {
				return errors.New("bad request")
			}
			out.(*tg.UpdatesBox).Updates = &tg.UpdateShortSentMessage{ID: 24}
		default:
			return fmt.Errorf("unexpected %T", in)
		}
		return nil
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ct, st := mcp.NewInMemoryTransports()
	s := server([]*account{a}, active, time.Second)
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 167 {
		t.Fatal(err, len(tools.Tools))
	}
	for _, meta := range tools.Tools {
		if meta.Annotations.ReadOnlyHint && *meta.Annotations.DestructiveHint {
			t.Error(meta.Name)
		}
	}
	for _, tt := range []struct {
		name string
		args object
		want string
	}{
		{"get_messages", object{"chat_id": 42, "page": 2, "page_size": 5}, "text-21"},
		{"send_message", object{"chat_id": "42", "message": "<b>hi</b>", "parse_mode": "html", "silent": true}, "24"},
		{"send_message", object{"chat_id": 42}, ""},
		{"get_me", object{"message": "not a valid field"}, ""},
		{"get_history", object{"chat_id": "42", "limit": -1}, ""},
	} {
		res, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: tt.name, Arguments: tt.args})
		if tt.want == "" {
			if e == nil && !res.IsError {
				t.Error("accepted invalid input", tt.name)
			}
			continue
		}
		if e != nil || res.IsError || !strings.Contains(res.Content[0].(*mcp.TextContent).Text, tt.want) {
			t.Fatalf("%s %v %+v", tt.name, e, res)
		}
	}
}

func TestWrongPeerNeverMutates(t *testing.T) {
	t.Parallel()
	var writes atomic.Int32
	a := testAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		if req, ok := in.(*tg.MessagesGetMessagesRequest); ok {
			var messages []tg.MessageClass
			for _, v := range req.ID {
				id := v.(*tg.InputMessageID).ID
				user := int64(42)
				if id == 101 {
					user = 99
				}
				messages = append(messages, message(id, user))
			}
			out.(*tg.MessagesMessagesBox).Messages = &tg.MessagesMessages{Messages: messages}
			return nil
		}
		writes.Add(1)
		return errors.New("unexpected")
	})
	ids := make([]int, 101)
	for i := range ids {
		ids[i] = i + 1
	}
	for _, name := range []string{"delete_message", "edit_message", "pin_message", "reply_to_message", "forward_message", "get_messages", "delete_messages_bulk", "download_media"} {
		in := input{ChatID: "42", MessageID: 101, FromChatID: "42", ToChatID: "99", NewText: "hello", Text: "hello"}
		if name == "get_messages" {
			in.MessageIDs = []int{101}
		}
		if name == "delete_messages_bulk" {
			in.MessageIDs = ids
		}
		if _, err := runTool(t, a, name, in); err == nil {
			t.Error(name)
		}
	}
	if writes.Load() != 0 {
		t.Fatal(writes.Load())
	}
}

func TestReadBoundary(t *testing.T) {
	t.Parallel()
	var writes atomic.Int32
	a := testAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		box := &tg.MessagesMessages{}
		switch v := in.(type) {
		case *tg.MessagesGetMessagesRequest:
			for _, x := range v.ID {
				box.Messages = append(box.Messages, message(x.(*tg.InputMessageID).ID, 42))
			}
		case *tg.MessagesGetPeerDialogsRequest:
			out.(*tg.MessagesPeerDialogs).Dialogs = []tg.DialogClass{&tg.Dialog{Peer: &tg.PeerUser{UserID: 42}, ReadInboxMaxID: 10}}
			return nil
		case *tg.MessagesGetHistoryRequest:
			if v.OffsetID == 12 {
				box.Messages = []tg.MessageClass{message(11, 42)}
			}
		case *tg.MessagesReadHistoryRequest:
			if v.MaxID != 12 {
				return errors.New("incorrect boundary")
			}
			writes.Add(1)
			return nil
		default:
			return errors.New("unexpected")
		}
		out.(*tg.MessagesMessagesBox).Messages = box
		return nil
	})
	in := input{ChatID: "42", MessageIDs: []int{12}}
	if _, e := runTool(t, a, "mark_messages_read", in); e == nil {
		t.Fatal("skipped unread")
	}
	in.MessageIDs = []int{11, 12}
	in.DryRun = true
	if _, e := runTool(t, a, "mark_messages_read", in); e != nil || writes.Load() != 0 {
		t.Fatal(e)
	}
	in.DryRun = false
	if _, e := runTool(t, a, "mark_messages_read", in); e != nil || writes.Load() != 1 {
		t.Fatal(e)
	}
}

func TestFilteredHistoryAndExports(t *testing.T) {
	t.Parallel()
	a := testAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		box := &tg.MessagesMessages{}
		switch v := in.(type) {
		case *tg.MessagesSearchGlobalRequest:
			box.Messages = []tg.MessageClass{message(12, 42), message(11, 99)}
		case *tg.MessagesGetHistoryRequest:
			if v.OffsetID == 0 {
				box.Messages = []tg.MessageClass{message(12, v.Peer.(*tg.InputPeerUser).UserID)}
			}
		default:
			return errors.New("unexpected")
		}
		out.(*tg.MessagesMessagesBox).Messages = box
		return nil
	})
	a.gate.SetPolicy(chatPolicy(t, "", "99"))
	got, err := runTool(t, a, "search_global", input{Query: "text"})
	if err != nil || strings.Contains(got, "text-11") || !strings.Contains(got, "text-12") {
		t.Fatal(got, err)
	}
	in := input{ChatID: "99", OutputPath: "test.json"}
	if _, e := runTool(t, a, "export_chat_history", in); e == nil {
		t.Fatal("blocked export")
	}
	a.gate.SetPolicy(gate.Policy{})
	for _, id := range []scalar{"42", "99", "42"} {
		in.ChatID = id
		if _, e := runTool(t, a, "export_chat_history", in); e != nil {
			t.Fatal(e)
		}
	}
	data, e := os.ReadFile(filepath.Join(a.files.Roots()[0], in.OutputPath))
	var result archive
	if e != nil || json.Unmarshal(data, &result) != nil || len(result.Chats) != 2 {
		t.Fatal(e, string(data))
	}
}

func TestFileTransfer(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := files.Fixed(dir).Scope(t.Context(), nil)
	write := func(w io.Writer) error { _, e := io.WriteString(w, "hello"); return e }
	if _, e := p.Write("download_media", "a", false, write); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Write("download_media", "a", false, write); e == nil {
		t.Fatal("overwritten")
	}
	if _, e := p.Write("download_media", "b", false, func(w io.Writer) error { return io.ErrUnexpectedEOF }); e == nil {
		t.Fatal("incomplete")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatal(entries)
	}
	if _, e := (&cappedWriter{io.Discard, 1}).Write([]byte("too much")); e == nil {
		t.Fatal("size")
	}
	d := &tg.Document{ID: 21, Size: 400, AccessHash: 333, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "../../report.pdf"}}}
	info, e := mediaInfo(&tg.MessageMediaDocument{Document: d})
	b, _ := json.Marshal(info)
	if e != nil || info.Name != "report.pdf" || strings.Contains(string(b), "333") {
		t.Fatal(info, e)
	}
}

func TestDialogFilterAndScopedTopic(t *testing.T) {
	t.Parallel()
	c := &tg.Channel{ID: 12, AccessHash: 13, Forum: true, Megagroup: true, Title: "Team\nNews"}
	p := &tg.PeerChannel{ChannelID: 12}
	a := testAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := in.(type) {
		case *tg.MessagesGetDialogsRequest:
			if _, ok := v.GetFolderID(); !ok {
				return errors.New("missing explicit folder zero")
			}
			out.(*tg.MessagesDialogsBox).Dialogs = &tg.MessagesDialogs{
				Dialogs: []tg.DialogClass{&tg.Dialog{Peer: p, UnreadCount: 2}, &tg.Dialog{Peer: &tg.PeerUser{UserID: 42}}},
				Chats:   []tg.ChatClass{c}, Users: []tg.UserClass{&tg.User{ID: 42, FirstName: "Bob"}},
				Messages: []tg.MessageClass{&tg.Message{PeerID: p, ID: 33, Message: "hidden preview"}},
			}
		case *tg.MessagesGetHistoryRequest:
			allowed := &tg.Message{ID: 11, Message: "allowed", PeerID: p}
			allowed.SetReplyTo(&tg.MessageReplyHeader{ForumTopic: true, ReplyToTopID: 9})
			out.(*tg.MessagesMessagesBox).Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{
				&tg.Message{ID: 12, Message: "private", PeerID: p},
				allowed,
				&tg.MessageService{ID: 9, PeerID: p, Action: &tg.MessageActionTopicCreate{}},
			}}
		default:
			return fmt.Errorf("%T", in)
		}
		return nil
	})
	got, e := runTool(t, a, "list_chats", input{Archived: new(false), IncludeLastMessage: new(true), UnreadOnly: true})
	if e != nil || !strings.Contains(got, "Team News") || strings.Contains(got, "hidden preview") || strings.Contains(got, "Bob") {
		t.Fatal(got, e)
	}
	a.gate.SetPolicy(chatPolicy(t, "-1000000000012:9", ""))
	got, e = runTool(t, a, "get_history", input{ChatID: "-1000000000012"})
	if e != nil || strings.Contains(got, "private") || !strings.Contains(got, "allowed") || !strings.Contains(got, "messageActionTopicCreate") {
		t.Fatal(got, e)
	}
	if _, e = runTool(t, a, "get_history", input{ChatID: "-1000000000012", TopicID: 10}); e == nil {
		t.Fatal("wrong topic")
	}
}

func TestSendFile(t *testing.T) {
	t.Parallel()
	var parts, sends atomic.Int32
	invoke := telegram.InvokeFunc(func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := in.(type) {
		case *tg.UploadSaveFilePartRequest:
			if string(v.Bytes) != "contents" {
				return errors.New("bytes")
			}
			out.(*tg.BoolBox).Bool = &tg.BoolTrue{}
			parts.Add(1)
		case *tg.MessagesSendMediaRequest:
			if v.Peer.(*tg.InputPeerUser).UserID != 42 || v.Message != "caption" || !v.Media.(*tg.InputMediaUploadedDocument).ForceFile {
				return errors.New("destination")
			}
			out.(*tg.UpdatesBox).Updates = &tg.UpdateShortSentMessage{ID: 333}
			sends.Add(1)
		default:
			return fmt.Errorf("unexpected %T", in)
		}
		return nil
	})
	a := testAccount(t, invoke)
	a.client = telegram.NewClient(1, "test", telegram.Options{Middlewares: []telegram.Middleware{telegram.MiddlewareFunc(func(tg.Invoker) telegram.InvokeFunc { return invoke })}})
	defer a.client.Close()
	fp, e := files.New(config.Files{Roots: a.files.Roots(), ServerOnly: true, DownloadSubdir: "downloads", Extensions: map[string][]string{"send_file": {".txt"}}}, "")
	if e != nil {
		t.Fatal(e)
	}
	a.files = fp
	if e := os.WriteFile(filepath.Join(a.files.Roots()[0], "report.txt"), []byte("contents"), 0600); e != nil {
		t.Fatal(e)
	}
	in := input{ChatID: "42", FilePath: "report.txt", ForceDocument: true, Caption: "caption"}
	got, e := runTool(t, a, "send_file", in)
	if e != nil || !strings.Contains(got, "333") {
		t.Fatal(got, e)
	}
	in.FilePath = "../report.txt"
	if _, e = runTool(t, a, "send_file", in); e == nil || parts.Load() != 1 || sends.Load() != 1 {
		t.Fatal(e, parts.Load(), sends.Load())
	}
}

func TestCompatArguments(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body string }{
		{"export_chat_history", `{"chat_id":[42,"@team"],"output_path":"team.json"}`},
		{"send_file", `{"chat_id":42,"file_path":["a.txt","b.txt"]}`},
		{"forward_message", `{"from_chat_id":42,"to_chat_id":99,"message_id":[9,10]}`},
		{"create_poll", `{"chat_id":"42","question":"test","options":["a",{"text":"b","correct":true}],"quiz_mode":true}`},
		{"list_messages", `{"chat_id":"-1000000000012","topic_id":"9"}`},
	} {
		var in input
		if e := json.Unmarshal([]byte(tc.body), &in); e != nil {
			t.Fatal(e)
		}
		var values any
		json.Unmarshal([]byte(tc.body), &values)
		for _, v := range registry {
			if v.name == tc.name {
				schema, e := v.schema().Resolve(nil)
				if e != nil {
					t.Fatal(e)
				}
				if e = schema.Validate(values); e != nil {
					t.Fatal(tc.name, e)
				}
				r := request{input: in, tool: v}
				if e = r.validate(); e != nil {
					t.Fatal(tc.name, e)
				}
			}
		}
	}
}

func TestTelegramRequests(t *testing.T) {
	t.Parallel()
	// Encode the outbound requests with gotd to catch missing required TL fields.
	var called string
	a := testAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		if e := in.Encode(&bin.Buffer{}); e != nil {
			t.Errorf("encode %T: %v", in, e)
			return e
		}
		called = fmt.Sprintf("%T", in)
		switch v := out.(type) {
		case *tg.UpdatesBox:
			v.Updates = &tg.Updates{}
		case *tg.BoolBox:
			v.Bool = &tg.BoolTrue{}
		case *tg.MessagesMessagesBox:
			m := message(7, 42)
			m.Media = &tg.MessageMediaPoll{Poll: tg.Poll{Answers: []tg.PollAnswerClass{&tg.PollAnswer{Option: []byte("a")}}}}
			m.ReplyMarkup = &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{{Text: "Choose", Type: &tg.InlineButtonTypeCallback{Data: []byte("go")}}}}}}
			v.Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{m}}
		case *tg.MessagesAllStickersBox:
			v.AllStickers = &tg.MessagesAllStickers{}
		case *tg.MessagesStickerSetBox:
			v.StickerSet = &tg.MessagesStickerSet{}
		case *tg.PhotosPhotosBox:
			v.Photos = &tg.PhotosPhotos{}
		case *tg.MessagesChatInviteJoinResultBox:
			v.ChatInviteJoinResult = &tg.MessagesChatInviteJoinResultOk{Updates: &tg.Updates{}}
		case *tg.MessagesForumTopics:
			v.Topics = []tg.ForumTopicClass{&tg.ForumTopic{ID: 9, TopMessage: 15}}
		case *tg.ExportedMessageLink:
			v.Link = "https://example.invalid"
		case *tg.MessagesAffectedHistory, *tg.MessagesAffectedMessages, *tg.MessagesBotCallbackAnswer, *tg.MessagesMessageReactionsList, *tg.ChannelsSendAsPeers, *tg.ContactsFound:
		default:
			return fmt.Errorf("unhandled %T", out)
		}
		return nil
	})
	c := &tg.Channel{ID: 12, AccessHash: 123, Forum: true, Megagroup: true, Title: "Team"}
	c.SetUsername("team")
	if err := a.peers.Apply(t.Context(), nil, []tg.ChatClass{c}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, rpc string
		in        input
	}{
		{"mute_chat", "AccountUpdateNotifySettings", input{}},
		{"unmute_chat", "AccountUpdateNotifySettings", input{}},
		{"archive_chat", "FoldersEditPeerFolders", input{}},
		{"unarchive_chat", "FoldersEditPeerFolders", input{}},
		{"search_public_chats", "ContactsSearch", input{Query: "Alice"}},
		{"subscribe_public_channel", "ChannelsJoinChannel", input{Channel: "-1000000000012"}},
		{"list_topics", "MessagesGetForumTopics", input{ChatID: "-1000000000012"}},
		{"mark_topic_as_read", "MessagesReadDiscussion", input{ChatID: "-1000000000012", TopicID: 9}},
		{"list_forum_topic_icons", "MessagesGetStickerSet", input{}},
		{"enable_forum_topics", "ChannelsToggleForum", input{ChatID: "-1000000000012"}},
		{"create_forum_topic", "MessagesCreateForumTopic", input{ChatID: "-1000000000012", Title: "New"}},
		{"edit_forum_topic", "MessagesEditForumTopic", input{ChatID: "-1000000000012", TopicID: 9, Closed: new(false)}},
		{"delete_forum_topic", "MessagesDeleteTopicHistory", input{ChatID: "-1000000000012", TopicID: 9}},
		{"get_message_link", "ChannelsExportMessageLink", input{ChatID: "-1000000000012", MessageID: 7}},
		{"get_pinned_messages", "MessagesSearch", input{}},
		{"search_messages", "MessagesSearch", input{Query: "test"}},
		{"list_messages", "MessagesSearch", input{FromDate: "2026-02-01"}},
		{"get_scheduled_messages", "MessagesGetScheduledHistory", input{}},
		{"send_scheduled_message", "MessagesSendMessage", input{ScheduleDate: "2037-01-01", Message: "later"}},
		{"delete_scheduled_message", "MessagesDeleteScheduledMessages", input{MessageIDs: []int{7}}},
		{"mark_as_read", "MessagesReadHistory", input{}},
		{"save_draft", "MessagesSaveDraft", input{Message: "draft"}},
		{"clear_draft", "MessagesSaveDraft", input{}},
		{"get_drafts", "MessagesGetAllDrafts", input{}},
		{"reply_to_message", "MessagesSendMessage", input{MessageID: 7, Text: "reply"}},
		{"edit_message", "MessagesEditMessage", input{MessageID: 7, NewText: "change"}},
		{"delete_message", "MessagesDeleteMessages", input{MessageID: 7}},
		{"delete_chat_history", "MessagesDeleteHistory", input{}},
		{"send_reaction", "MessagesSendReaction", input{MessageID: 7, Emoji: "👍"}},
		{"remove_reaction", "MessagesSendReaction", input{MessageID: 7}},
		{"get_message_reactions", "MessagesGetMessageReactionsList", input{MessageID: 7}},
		{"create_poll", "MessagesSendMedia", input{Question: "Test", Options: []pollOption{{Text: "A"}, {Text: "B"}}}},
		{"vote_poll", "MessagesSendVote", input{MessageID: 7, OptionIndices: []int{0}}},
		{"pin_message", "MessagesUpdatePinnedMessage", input{MessageID: 7}},
		{"unpin_message", "MessagesUpdatePinnedMessage", input{MessageID: 7}},
		{"unpin_all_messages", "MessagesUnpinAllMessages", input{}},
		{"forward_message", "MessagesForwardMessages", input{FromChatID: "42", ToChatID: "99", MessageID: 7}},
		{"forward_messages", "MessagesForwardMessages", input{FromChatID: "42", ToChatID: "99", MessageIDs: []int{7}}},
		{"press_inline_button", "MessagesGetBotCallbackAnswer", input{MessageID: 7, ButtonIndex: new(0)}},
		{"list_inline_buttons", "MessagesGetMessages", input{MessageID: 7}},
		{"get_send_as", "ChannelsGetSendAs", input{}},
		{"set_default_send_as", "MessagesSaveDefaultSendAs", input{SendAs: "99"}},
		{"report_spam", "MessagesReportSpam", input{}},
		{"send_typing", "MessagesSetTyping", input{Seconds: 0.001}},
		{"list_photos", "PhotosGetUserPhotos", input{}},
		{"get_sticker_sets", "MessagesGetAllStickers", input{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called = ""
			if tc.in.ChatID == "" && tc.in.Channel == "" {
				tc.in.ChatID = "42"
			}
			_, e := runTool(t, a, tc.name, tc.in)
			if e != nil || called != "*tg."+tc.rpc+"Request" {
				t.Errorf("got %s, %v", called, e)
			}
		})
	}
}
