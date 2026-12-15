package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func phaseThreeAccount(t *testing.T, invoke telegram.InvokeFunc) *account {
	t.Helper()
	a := phaseTwoAccount(t, invoke)
	a.files.serverOnly = true
	a.transfers = new(transfers)
	a.client = telegram.NewClient(1, "test", telegram.Options{FileDCRegularOnly: true, Middlewares: []telegram.Middleware{telegram.MiddlewareFunc(func(tg.Invoker) telegram.InvokeFunc { return invoke })}})
	t.Cleanup(func() { a.client.Close() })
	return a
}

func TestEventsAndCheckpoints(t *testing.T) {
	t.Setenv("TELEGRAM_EVENT_LOG_SIZE", "2")
	t.Setenv("TELEGRAM_EVENT_FEED", "false")
	path := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("TELEGRAM_EVENT_FEED_FILE", path)
	a := phaseThreeAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		req, ok := in.(*tg.MessagesGetHistoryRequest)
		if !ok || req.MinID != 2 || req.OffsetID != 3 || req.AddOffset != -2 {
			return invalid
		}
		out.(*tg.MessagesMessagesBox).Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{message(4, 42), message(3, 42)}}
		return nil
	})
	l, e := newEvents()
	if e != nil {
		t.Fatal(e)
	}
	a.events = l
	defer l.stop()
	a.policy.block, _ = parseChats("99", false)
	call := func(name string, in input) string {
		t.Helper()
		v, e := runTool(t, a, name, in)
		if e != nil {
			t.Fatal(name, e)
		}
		return v
	}
	for i := 1; i <= 3; i++ {
		a.recordUpdates(t.Context(), &tg.UpdateShortMessage{ID: i, UserID: 42, Message: "private"})
	}
	a.recordUpdates(t.Context(), &tg.UpdateShortMessage{ID: 4, UserID: 99, Message: "blocked"})
	got := call("wait_for_events", input{Timeout: new(0.0)})
	if !strings.Contains(got, `"gap":true`) || !strings.Contains(got, `"last_seq":3`) || strings.Contains(got, `"message_id":1`) || strings.Contains(got, "blocked") {
		t.Fatal(got)
	}
	if v := call("wait_for_events", input{Boot: "old"}); !strings.Contains(v, `"reset":true`) {
		t.Fatal(v)
	}
	if v := call("get_messages_after", input{ChatID: "42", AfterID: new(2), Limit: 2}); !strings.Contains(v, `"next_after_id":4`) || strings.Index(v, "text-4") < strings.Index(v, "text-3") {
		t.Fatal(v)
	}
	if v := call("get_messages_after_batch", input{Checkpoints: []checkpoint{{"42", 2}, {"99", 8}}, LimitPerChat: 2}); !strings.Contains(v, `"next_after_id":8`) || !strings.Contains(v, `"status":"ok"`) {
		t.Fatal(v)
	}
	if _, e := newEvents(filepath.Dir(path)); e == nil {
		t.Fatal("allowed feed in transfer root")
	}
	if v := call("wait_for_new_message", input{ChatID: "42", Timeout: new(0.0)}); !strings.Contains(v, `"count":3`) {
		t.Fatal(v)
	}
	if v := call("wait_for_settled_message", input{ChatID: "42", SettleMS: 2, MaxWaitMS: 1000}); !strings.Contains(v, `"message_count":3`) {
		t.Fatal(v)
	}
	if v := call("wait_for_new_message", input{Timeout: new(0.0)}); !strings.Contains(v, `"event":false`) {
		t.Fatal(v)
	}
	call("enable_incoming_feed", input{SettleMS: 10})
	if v := call("incoming_feed_status", input{}); !strings.Contains(v, `"enabled":true`) {
		t.Fatal(v)
	}
	a.recordUpdates(t.Context(), &tg.UpdateShortMessage{ID: 7, UserID: 42, Message: "secret text"})
	deadline := time.Now().Add(time.Second)
	for {
		b, e := os.ReadFile(path)
		if e == nil && bytes.Contains(b, []byte("message_count")) {
			if bytes.Contains(b, []byte("secret text")) {
				t.Fatal("body in feed")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("missing feed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	call("disable_incoming_feed", input{})
}

func TestExtraRPCs(t *testing.T) {
	count := 1
	a := phaseThreeAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := out.(type) {
		case *tg.MessagesQuickRepliesBox:
			v.QuickReplies = &tg.MessagesQuickReplies{QuickReplies: []tg.QuickReply{{ShortcutID: 2, Shortcut: "hello", TopMessage: 9, Count: count}}, Messages: []tg.MessageClass{message(9, 42)}}
		case *tg.UpdatesBox:
			switch req := in.(type) {
			case *tg.MessagesEditMessageRequest:
				if req.QuickReplyShortcutID != 2 || req.ID != 9 {
					return invalid
				}
			case *tg.MessagesSendMessageRequest:
				if req.QuickReplyShortcut == nil {
					return invalid
				}
			default:
				return invalid
			}
			v.Updates = &tg.Updates{}
		case *tg.MessagesChatsBox:
			v.Chats = &tg.MessagesChats{Chats: []tg.ChatClass{&tg.Community{ID: 120, Title: "Community", AccessHash: 999999}}}
		case *tg.CommunitiesParticipantJoinedChats:
			v.CreatorChatIDs = []int64{12}
			v.Chats = []tg.ChatClass{&tg.Channel{ID: 12, Title: "Project", Megagroup: true}}
		case *tg.MessagesChatFull:
			v.FullChat = &tg.ChannelFull{ID: 14, CanViewStats: true}
		case *tg.StatsBroadcastStats:
			v.GrowthGraph = &tg.StatsGraphAsync{Token: "secret token"}
		case *tg.StatsMegagroupStats:
			v.MembersGraph = &tg.StatsGraph{JSON: tg.DataJSON{Data: `{"value":12}`}}
		case *tg.StatsGraphBox:
			v.StatsGraph = &tg.StatsGraph{JSON: tg.DataJSON{Data: `{"value":13}`}}
		case *tg.StatsMessageStats:
			v.ViewsGraph = &tg.StatsGraph{JSON: tg.DataJSON{Data: `{"value":14}`}}
		case *tg.MessagesAllStickersBox:
			v.AllStickers = &tg.MessagesAllStickers{Sets: []tg.StickerSet{{Title: "Sample pack", AccessHash: 999999}}}
		case *tg.MessagesStickerSetBox:
			v.StickerSet = &tg.MessagesStickerSet{Set: tg.StickerSet{Title: "Sample pack"}, Documents: []tg.DocumentClass{&tg.Document{ID: 321, AccessHash: 999999}}}
		default:
			return fmt.Errorf("unexpected %T", in)
		}
		return nil
	})
	if e := a.peers.Apply(t.Context(), nil, []tg.ChatClass{&tg.Channel{ID: 14, Broadcast: true, AccessHash: 123}}); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		name string
		in   input
		want string
	}{
		{"list_communities", input{}, "Community"},
		{"get_community_chats", input{Community: "120"}, "Project"},
		{"get_quick_replies", input{}, "text-9"},
		{"set_quick_reply", input{Shortcut: "/hello", Message: "Hi"}, "ok"},
		{"set_quick_reply", input{Shortcut: "other", Message: "Hi"}, "ok"},
		{"get_channel_stats", input{ChatID: groupID}, "12"},
		{"get_channel_stats", input{ChatID: "-1000000000014", Graphs: []string{"growth"}}, "13"},
		{"get_message_stats", input{ChatID: "-1000000000014", MessageID: 7}, "14"},
		{"get_custom_emoji_packs", input{}, "Sample pack"},
		{"get_custom_emoji_pack", input{Pack: "https://t.me/addemoji/Test"}, "321"},
	} {
		v, e := runTool(t, a, tc.name, tc.in)
		if e != nil || !strings.Contains(v, tc.want) || strings.Contains(v, "secret token") || strings.Contains(v, "999999") {
			t.Fatal(tc.name, v, e)
		}
	}
	count = 2
	if _, e := runTool(t, a, "set_quick_reply", input{Shortcut: "hello", Message: "no"}); e == nil {
		t.Fatal("replaced multi-message shortcut")
	}
}

func TestMediaMCP(t *testing.T) {
	var b bytes.Buffer
	if e := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 128, 96)), nil); e != nil {
		t.Fatal(e)
	}
	data := b.Bytes()
	photo := &tg.Photo{ID: 21, AccessHash: 123, Sizes: []tg.PhotoSizeClass{&tg.PhotoSize{Type: "x", W: 128, H: 96, Size: len(data)}}}
	doc := &tg.Document{ID: 21, Size: int64(len(data)), MimeType: "image/jpeg", Thumbs: photo.Sizes}
	t.Setenv("TELEGRAM_TRANSCRIBE_ENGINE", "telegram")
	t.Setenv("TELEGRAM_TRANSCRIBE", "on-demand")
	a := phaseThreeAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := out.(type) {
		case *tg.PhotosPhotosBox:
			v.Photos = &tg.PhotosPhotos{Photos: []tg.PhotoClass{photo, photo}}
		case *tg.MessagesMessagesBox:
			msg := message(17, 42)
			msg.Media = &tg.MessageMediaDocument{Voice: true, Document: doc}
			v.Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{msg}}
		case *tg.MessagesTranscribedAudio:
			v.Text = "sample transcript"
		case *tg.DocumentClassVector:
			v.Elems = []tg.DocumentClass{doc}
		case *tg.UploadFileBox:
			v.File = &tg.UploadFile{Type: &tg.StorageFileJpeg{}, Bytes: data}
		default:
			return fmt.Errorf("unexpected %T", in)
		}
		return nil
	})
	active, _ := exposed("read-only", registry)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ct, st := mcp.NewInMemoryTransports()
	ss, e := server([]*account{a}, active, time.Second*5).Connect(ctx, st, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer ss.Close()
	cs, e := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	saved, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "open_photo", Arguments: object{"chat_id": 42, "save_path": "test.jpg"}})
	if err != nil || !saved.IsError || !strings.Contains(saved.Content[0].(*mcp.TextContent).Text, "download_media") {
		t.Fatal(saved, err)
	}
	for _, tc := range []struct {
		name string
		args object
	}{
		{"open_photo", object{"chat_id": 42, "photo_id": "21"}},
		{"get_photo_sheet", object{"chat_id": 42, "columns": 2}},
		{"preview_custom_emoji", object{"document_id": "21"}},
		{"inspect_document", object{"chat_id": 42, "message_id": 17}},
		{"transcribe_voice", object{"chat_id": 42, "message_id": 17}},
	} {
		result, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: tc.name, Arguments: tc.args})
		if e != nil {
			t.Fatal(tc.name, e)
		}
		if result.IsError {
			t.Fatal(tc.name, result.Content[0].(*mcp.TextContent).Text)
		}
		if tc.name == "transcribe_voice" {
			if !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "sample transcript") {
				t.Fatal(tc.name)
			}
			continue
		}
		if len(result.Content) != 2 {
			t.Fatal(tc.name, len(result.Content))
		}
		if _, e := jpeg.Decode(bytes.NewReader(result.Content[1].(*mcp.ImageContent).Data)); e != nil {
			t.Fatal(e)
		}
	}
}

func TestVideo(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, e := exec.LookPath(tool); e != nil {
			t.Skip(tool)
		}
	}
	file := filepath.Join(t.TempDir(), "sample.mp4")
	if b, e := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=red:s=160x120:r=10:d=1", "-c:v", "mpeg4", file).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	a := phaseThreeAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := out.(type) {
		case *tg.MessagesMessagesBox:
			m := message(3, 42)
			m.Media = &tg.MessageMediaDocument{Video: true, Document: &tg.Document{ID: 1, MimeType: "video/mp4", Size: int64(len(data))}}
			v.Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{m}}
		case *tg.UploadFileBox:
			v.File = &tg.UploadFile{Bytes: data}
		default:
			return invalid
		}
		return nil
	})
	got, e := runTool(t, a, "view_video", input{ChatID: "42", MessageID: 3, MaxFrames: 2})
	if e != nil || !strings.Contains(got, `"frame_seconds":[0,0.5]`) {
		t.Fatal(got, e)
	}
}

func TestTranscriptionOptIn(t *testing.T) {
	t.Setenv("TELEGRAM_TRANSCRIBE_ENGINE", "")
	if _, e := speechEngine("groq"); e == nil {
		t.Fatal("implicit upload")
	}
	t.Setenv("TELEGRAM_TRANSCRIBE_ENGINE", "openai")
	t.Setenv("TELEGRAM_TRANSCRIBE", "on-demand")
	if _, e := speechEngine("groq"); e == nil {
		t.Fatal("engine switch")
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/v1/audio/transcriptions" || req.FormValue("model") != "whisper-1" {
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(object{"text": "sample"})
	}))
	defer ts.Close()
	t.Setenv("TELEGRAM_TRANSCRIBE_OPENAI_URL", ts.URL+"/v1")
	t.Setenv("TELEGRAM_TRANSCRIBE_OPENAI_API_KEY", "")
	r := request{ctx: t.Context()}
	if _, e := r.speech("openai", []byte("audio")); e != nil {
		t.Fatal(e)
	}
}
