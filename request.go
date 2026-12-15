package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type actionError string

func (e actionError) Error() string { return string(e) }

var invalid = errors.New("invalid arguments")

type object = map[string]any
type scalar string

func (s *scalar) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, (*string)(s))
	}
	if _, err := strconv.ParseInt(string(b), 10, 64); err != nil {
		return invalid
	}
	*s = scalar(b)
	return nil
}

type customEmoji struct {
	Emoji string `json:"emoji"`
	ID    scalar `json:"id"`
}

type pollOption struct {
	Text    string `json:"text"`
	Correct bool   `json:"correct,omitempty"`
}

func (o *pollOption) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &o.Text)
	}
	type plain pollOption
	return json.Unmarshal(b, (*plain)(o))
}

// The reference accepts a single value or a batch under the same parameter.
func (in *input) UnmarshalJSON(data []byte) error {
	type plain input
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if string(raw["photo_id"]) == `""` {
		return invalid
	}
	if v := raw["contacts"]; len(v) > 0 && v[0] == '[' {
		raw["import_list"] = v
		delete(raw, "contacts")
	}
	for key, plural := range map[string]string{"chat_id": "chat_ids", "message_id": "message_ids", "file_path": "file_paths"} {
		if v := raw[key]; len(v) > 0 && v[0] == '[' {
			raw[plural] = v
			delete(raw, key)
		}
	}
	for _, key := range []string{"topic_id", "message_id"} {
		if v := raw[key]; len(v) > 0 && v[0] == '"' {
			var value string
			if json.Unmarshal(v, &value) != nil {
				return invalid
			}
			n, e := strconv.ParseInt(value, 10, 32)
			if e != nil || n <= 0 {
				return invalid
			}
			raw[key] = json.RawMessage(strconv.FormatInt(n, 10))
		}
	}
	if v := raw["options"]; len(v) > 0 && v[0] == '"' {
		var value string
		if json.Unmarshal(v, &value) != nil {
			return invalid
		}
		if strings.HasPrefix(strings.TrimSpace(value), "[") {
			if !json.Valid([]byte(value)) {
				return invalid
			}
			raw["options"] = json.RawMessage(value)
		} else {
			values := strings.Split(value, ",")
			for i := range values {
				values[i] = strings.TrimSpace(values[i])
			}
			raw["options"], _ = json.Marshal(values)
		}
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	*in = input{}
	return json.Unmarshal(b, (*plain)(in))
}

func (t tool) schema() *jsonschema.Schema {
	s, err := jsonschema.For[input](nil)
	if err != nil {
		panic(err)
	}
	fields := s.Properties
	s.Properties = map[string]*jsonschema.Schema{}
	s.Required = strings.Fields(t.required)
	if t.name == "prepare_media_stream" || t.name == "send_local_document" {
		s.Required = append(s.Required, "account")
	}
	for _, k := range strings.Fields("account " + t.required + " " + t.optional) {
		f := fields[k]
		if f == nil {
			panic(k)
		}
		switch k {
		case "mode":
			f.Enum = []any{"patch", "replace"}
			f.Description = "Use patch to keep omitted rights. Default replace resets omitted rights."
		case "key":
			f.Enum = []any{"status", "phone", "profile_photo"}
		case "patch":
			f = &jsonschema.Schema{Type: "object", Description: "Private folder fields. Omitted fields stay unchanged. Peer lists replace membership using marked IDs."}
		case "contacts":
			if t.name == "import_contacts" {
				f = fields["import_list"]
			}
		case "checkpoints":
			f.Items.Properties["chat_id"] = &jsonschema.Schema{Types: []string{"string", "integer"}}
		case "community", "document_id", "group_id", "contact_id", "photo_id", "username", "chat_id", "from_chat_id", "to_chat_id", "user_id", "channel", "send_as", "gif_id", "icon_emoji_id", "media_id", "schedule_date", "query_id":
			f = &jsonschema.Schema{Types: []string{"string", "integer"}}
			if strings.Contains(k, "chat_id") {
				f.Description = "Exact marked Telegram ID, @username or saved alias"
			}
		case "user_ids", "allow_users", "disallow_users", "chat_ids":
			f.Items = &jsonschema.Schema{Types: []string{"string", "integer"}}
		case "custom_emojis":
			f.Items.Properties["id"] = &jsonschema.Schema{Types: []string{"string", "integer"}}
		case "options":
			f.Items = &jsonschema.Schema{AnyOf: []*jsonschema.Schema{f.Items, {Type: "string"}}}
		case "parse_mode":
			f.Description = "plain, html, markdown or md"
		case "output_path", "file_path":
			f.Description = "Path inside an allowed directory"
		}
		switch {
		case k == "chat_id" && t.name == "export_chat_history", k == "message_id" && t.name == "forward_message", k == "file_path" && t.name == "send_file":
			f = &jsonschema.Schema{AnyOf: []*jsonschema.Schema{f, {Type: "array", Items: new(*f), MinItems: new(1)}}}
		case k == "topic_id" || k == "message_id" && (t.name == "list_inline_buttons" || t.name == "press_inline_button"):
			f = &jsonschema.Schema{Types: []string{"integer", "string"}}
		case k == "options":
			f = &jsonschema.Schema{AnyOf: []*jsonschema.Schema{f, {Type: "string"}}}
		}
		s.Properties[k] = f
	}
	return s
}

type request struct {
	ctx    context.Context
	images []mcp.Content
	*account
	input
	tool
	session *mcp.ServerSession
	peer    peers.Peer
	dst     tg.InputPeerClass
}

func (r *request) execute() (string, error) {
	if err := r.validate(); err != nil {
		return "", err
	}
	target := r.ChatID
	switch r.name {
	case "set_contact_alias":
		if strings.HasPrefix(string(target), "+") {
			p, e := r.byPhone(string(target))
			if e != nil {
				return "", e
			}
			target = scalar(strconv.FormatInt(int64(p.TDLibPeerID()), 10))
		}
	case "invite_to_group", "promote_admin", "demote_admin":
		target = r.GroupID
	case "get_contact_chats", "get_last_interaction":
		target = r.ContactID
	case "get_full_user":
		target = namedUser(r.Username)
	case "get_bot_info", "set_bot_commands":
		target = scalar("@" + strings.TrimPrefix(r.BotUsername, "@"))
	case "delete_contact", "block_user", "unblock_user", "get_user_photos", "get_user_status":
		target = r.UserID
	case "forward_message", "forward_messages":
		target = r.ToChatID
	case "get_common_chats":
		target = r.UserID
	case "resolve_username":
		target = "@" + scalar(strings.TrimPrefix(string(r.Username), "@"))
	case "subscribe_public_channel":
		target = r.Channel
	}
	var omit bool
	if target != "" && r.name != "export_chat_history" {
		var err error
		status := r.name == "mark_topic_as_read" || r.name == "mark_as_read" || r.name == "mark_messages_read" || r.name == "get_message_read_by"
		read := r.read || r.name == "send_local_document" || strings.HasPrefix(r.name, "export_") || r.name == "download_media" || r.DryRun
		switch r.name {
		case "get_messages_after", "wait_for_events", "wait_for_new_message", "wait_for_settled_message", "list_topics", "get_messages", "get_history", "search_messages", "list_messages":
			if r.TopicID == 0 {
				r.peer, err = r.scopedForum(r.ctx, string(target))
			} else {
				r.peer, _, err = r.resolve(r.ctx, string(target), r.TopicID, false, false)
			}
		default:
			r.peer, omit, err = r.resolve(r.ctx, string(target), r.TopicID, !read, status)
		}
		if err != nil {
			return "", err
		}
		if r.TopicID != 0 {
			c, ok := r.peer.(peers.Channel)
			if !ok || !c.Raw().Forum {
				return "", invalid
			}
		}
		r.dst = r.peer.InputPeer()
	}
	v, err := r.run(r)
	if err != nil {
		return "", err
	}
	if omit {
		return "Action response omitted because the chat is blocklisted.", nil
	}
	if v == nil {
		return "OK", nil
	}
	if str, ok := v.(string); ok {
		return str, nil
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func (r *request) validate() error {
	for _, field := range strings.Fields(r.required) {
		switch field {
		case "chat_id":
			if r.ChatID == "" && !(r.name == "export_chat_history" && len(r.ChatIDs) > 0) {
				return invalid
			}
		case "channel":
			if r.Channel == "" {
				return invalid
			}
		case "contact_id":
			if r.ContactID == "" {
				return invalid
			}
		case "group_id":
			if r.GroupID == "" {
				return invalid
			}
		case "user_id":
			if r.UserID == "" {
				return invalid
			}
		case "from_chat_id", "to_chat_id":
			if r.FromChatID == "" || r.ToChatID == "" {
				return invalid
			}
		case "message_id":
			if r.MessageID == 0 && !(r.name == "forward_message" && len(r.MessageIDs) > 0) {
				return invalid
			}
		case "message_ids":
			if len(r.MessageIDs) == 0 {
				return invalid
			}
		case "topic_id":
			if r.TopicID == 0 {
				return invalid
			}
		case "query":
			if strings.TrimSpace(r.Query) == "" {
				return invalid
			}
		case "title":
			if strings.TrimSpace(r.Title) == "" {
				return invalid
			}
		case "message":
			if strings.TrimSpace(r.Message) == "" {
				return invalid
			}
		case "schedule_date":
			if r.ScheduleDate == "" {
				return invalid
			}
		}
	}
	for _, v := range []int{r.MessageID, r.TopicID, r.ReplyTo, r.ReplyToMsgID, r.OffsetID, r.OffsetTopic, r.IconColor} {
		if v < 0 || v > math.MaxInt32 {
			return invalid
		}
	}
	if r.MaxID < 0 || r.name == "delete_chat_history" && r.MaxID > math.MaxInt32 || r.ContextSize < 0 || r.ContextSize > 49 || r.Seconds < 0 || r.Seconds > 30 && r.name != "toggle_slow_mode" {
		return invalid
	}
	if r.Page < 0 || r.Page > 10000 || r.PageSize < 0 || r.PageSize > 200 || r.PageSize > 100 && r.name != "get_participants" {
		return invalid
	}
	maxLimit := 100
	switch r.name {
	case "wait_for_events":
		maxLimit = 500
	case "list_topics":
		maxLimit = 200
	case "export_chat_history":
		maxLimit = math.MaxInt32
	}
	if r.Limit < 0 || r.Limit > maxLimit {
		return invalid
	}
	seen := map[int]bool{}
	for _, id := range r.MessageIDs {
		if id <= 0 || id > math.MaxInt32 || seen[id] {
			return invalid
		}
		seen[id] = true
	}
	if len(seen) > 100 && r.name != "delete_messages_bulk" {
		return invalid
	}
	return nil
}

func def[T comparable](v, fallback T) T {
	var zero T
	if v == zero {
		return fallback
	}
	return v
}

func flagOr(v *bool, d bool) bool {
	if v == nil {
		return d
	}
	return *v
}

func randomID() int64 { var b [8]byte; rand.Read(b[:]); return int64(binary.LittleEndian.Uint64(b[:])) }

func timestamp(s string) (int, error) {
	if s == "" {
		return 0, nil
	}
	if n, e := strconv.ParseInt(s, 10, 32); e == nil && n > 0 {
		return int(n), nil
	}
	for _, layout := range []string{time.RFC3339, time.DateTime, "2006-01-02 15:04", time.DateOnly} {
		if t, e := time.Parse(layout, s); e == nil && t.Unix() > 0 && t.Unix() <= math.MaxInt32 {
			return int(t.Unix()), nil
		}
	}
	return 0, invalid
}

func (r *request) schedule() (int, error) {
	n, err := timestamp(string(r.ScheduleDate))
	if err != nil || n != 0 && int64(n) <= time.Now().Unix() {
		return 0, invalid
	}
	return n, nil
}

func confirmed(ok bool, err error) (any, error) {
	if err == nil && !ok {
		return nil, errors.New("not confirmed")
	}
	return nil, err
}

func updates(v tg.UpdatesClass, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	var ids []int
	for _, u := range unpack(v) {
		switch m := u.(type) {
		case *tg.UpdateNewMessage:
			ids = append(ids, m.Message.GetID())
		case *tg.UpdateNewChannelMessage:
			ids = append(ids, m.Message.GetID())
		case *tg.UpdateNewScheduledMessage:
			ids = append(ids, m.Message.GetID())
		}
	}
	if m, ok := v.(*tg.UpdateShortSentMessage); ok {
		ids = []int{m.ID}
	}
	return object{"ok": true, "message_ids": ids}, nil
}

func unpack(v tg.UpdatesClass) []tg.UpdateClass {
	switch u := v.(type) {
	case *tg.Updates:
		return u.Updates
	case *tg.UpdatesCombined:
		return u.Updates
	case *tg.UpdateShort:
		return []tg.UpdateClass{u.Update}
	}
	return nil
}
