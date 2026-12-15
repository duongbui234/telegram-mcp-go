package main

import (
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

func topicOf(m tg.NotEmptyMessage) int {
	if v, ok := m.(*tg.MessageService); ok {
		if _, ok := v.Action.(*tg.MessageActionTopicCreate); ok {
			return m.GetID()
		}
	}
	h, _ := m.GetReplyTo()
	if v, ok := h.(*tg.MessageReplyHeader); ok && v.ForumTopic {
		return def(v.ReplyToTopID, v.ReplyToMsgID)
	}
	return 1
}

func cleanText(s string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\n' && c != '\t' || unicode.Is(unicode.Bidi_Control, c) {
			return -1
		}
		return c
	}, s)
}

func messageInfo(m tg.NotEmptyMessage) object {
	out := object{"id": m.GetID(), "chat_id": peerID(m.GetPeerID()), "date": time.Unix(int64(m.GetDate()), 0).UTC().Format(time.RFC3339), "outgoing": m.GetOut(), "text": ""}
	if from, ok := m.GetFromID(); ok {
		out["from_id"] = peerID(from)
	}
	if h, _ := m.GetReplyTo(); h != nil {
		if v, ok := h.(*tg.MessageReplyHeader); ok {
			out["reply_to"] = v.ReplyToMsgID
			if v.ForumTopic {
				out["topic_id"] = topicOf(m)
			}
		}
	}
	switch v := m.(type) {
	case *tg.Message:
		out["text"] = cleanText(v.Message)
		if v.GroupedID != 0 {
			out["album_id"] = strconv.FormatInt(v.GroupedID, 10)
		}
		if v.Media != nil {
			out["has_media"] = true
			out["media_type"] = v.Media.TypeName()
			if poll, ok := v.Media.(*tg.MessageMediaPoll); ok {
				answers := []string{}
				for _, a := range poll.Poll.Answers {
					if x, ok := a.(*tg.PollAnswer); ok {
						answers = append(answers, cleanText(x.Text.Text))
					}
				}
				out["question"] = cleanText(poll.Poll.Question.Text)
				out["options"] = answers
			}
		}
	case *tg.MessageService:
		if v.Action != nil {
			out["action"] = v.Action.TypeName()
		}
		if call, ok := v.Action.(*tg.MessageActionPhoneCall); ok {
			out["video"] = call.Video
			out["duration"] = call.Duration
			if call.Reason != nil {
				out["end_reason"] = strings.ToLower(strings.TrimPrefix(call.Reason.TypeName(), "phoneCallDiscardReason"))
			}
		}
	}
	return out
}

func (r *request) result(res tg.MessagesMessagesClass, err error) ([]tg.NotEmptyMessage, error) {
	if err != nil {
		return nil, err
	}
	page, ok := res.AsModified()
	if !ok {
		return nil, invalid
	}
	if err = r.peers.Apply(r.ctx, page.GetUsers(), page.GetChats()); err != nil {
		return nil, err
	}
	var out []tg.NotEmptyMessage
	for _, m := range page.GetMessages() {
		if msg, ok := m.AsNotEmpty(); ok {
			out = append(out, msg)
		}
	}
	return out, nil
}

// Outside channels Telegram looks up IDs across the entire account.
func (r *request) exact(p peers.Peer, ids []int) ([]tg.NotEmptyMessage, error) {
	if len(ids) == 0 || len(ids) > 100 {
		return nil, invalid
	}
	input := make([]tg.InputMessageClass, len(ids))
	for i, id := range ids {
		input[i] = &tg.InputMessageID{ID: id}
	}
	var res tg.MessagesMessagesClass
	var err error
	if c, ok := p.(peers.Channel); ok {
		res, err = r.api.ChannelsGetMessages(r.ctx, &tg.ChannelsGetMessagesRequest{Channel: c.InputChannel(), ID: input})
	} else {
		res, err = r.api.MessagesGetMessages(r.ctx, input)
	}
	msgs, err := r.result(res, err)
	if err != nil {
		return nil, err
	}
	byID := map[int]tg.NotEmptyMessage{}
	for _, m := range msgs {
		if peerID(m.GetPeerID()) != p.TDLibPeerID() {
			return nil, invalid
		}
		byID[m.GetID()] = m
	}
	ordered := make([]tg.NotEmptyMessage, len(ids))
	for i, id := range ids {
		if byID[id] == nil {
			return nil, invalid
		}
		ordered[i] = byID[id]
	}
	return ordered, nil
}

func (r *request) one(id int) (*tg.Message, error) {
	msgs, err := r.exact(r.peer, []int{id})
	if err != nil {
		return nil, err
	}
	m, ok := msgs[0].(*tg.Message)
	if !ok {
		return nil, invalid
	}
	return m, nil
}

func (r *request) dates() (int, int, error) {
	from, err := timestamp(r.FromDate)
	if err != nil {
		return 0, 0, err
	}
	to, err := timestamp(r.ToDate)
	if err != nil {
		return 0, 0, err
	}
	if len(r.ToDate) == 10 && strings.Contains(r.ToDate, "-") {
		to += 86400
	}
	if to != 0 && to <= from {
		return 0, 0, invalid
	}
	return from, to, nil
}

func (r *request) history() (any, error) {
	ctx, api := r.ctx, r.api
	limit := def(r.Limit, 20)
	if r.name == "get_history" || r.name == "get_pinned_messages" {
		limit = def(r.Limit, 100)
	}
	if r.name == "list_calls" {
		limit = def(r.Limit, 50)
	}
	if r.name == "get_messages" {
		limit = def(r.PageSize, 20)
	}
	skip := (def(r.Page, 1) - 1) * limit
	q := def(r.Query, r.SearchQuery)
	from, to, err := r.dates()
	if err != nil {
		return nil, err
	}
	var filter tg.MessagesFilterClass = &tg.InputMessagesFilterEmpty{}
	if r.name == "get_pinned_messages" {
		filter = &tg.InputMessagesFilterPinned{}
	}
	if r.name == "list_calls" {
		filter = &tg.InputMessagesFilterPhoneCalls{}
	}
	var msgs []tg.NotEmptyMessage
	switch {
	case len(r.MessageIDs) > 0:
		msgs, err = r.exact(r.peer, r.MessageIDs)
	case r.name == "get_scheduled_messages":
		msgs, err = r.result(api.MessagesGetScheduledHistory(ctx, &tg.MessagesGetScheduledHistoryRequest{Peer: r.dst}))
	case r.name == "get_message_context":
		size := def(r.ContextSize, 3)
		if _, e := r.exact(r.peer, []int{r.MessageID}); e != nil {
			return nil, e
		}
		msgs, err = r.result(api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: r.dst, OffsetID: r.MessageID, AddOffset: -size - 1, Limit: 2*size + 1}))
	case q != "" || from != 0 || to != 0 || r.name == "get_pinned_messages" || r.name == "list_calls":
		msgs, err = r.result(api.MessagesSearch(ctx, &tg.MessagesSearchRequest{Peer: r.dst, Q: q, Filter: filter, TopMsgID: r.TopicID, MinDate: from, MaxDate: to, OffsetID: r.OffsetID, AddOffset: skip, Limit: limit}))
	case r.TopicID > 1:
		msgs, err = r.result(api.MessagesGetReplies(ctx, &tg.MessagesGetRepliesRequest{Peer: r.dst, MsgID: r.TopicID, OffsetID: r.OffsetID, AddOffset: skip, Limit: limit}))
	default:
		msgs, err = r.result(api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: r.dst, OffsetID: r.OffsetID, AddOffset: skip, Limit: limit}))
	}
	if err != nil {
		return nil, err
	}
	out := []object{}
	for _, m := range msgs {
		if peerID(m.GetPeerID()) != r.peer.TDLibPeerID() {
			return nil, invalid
		}
		if (r.TopicID != 0 && topicOf(m) != r.TopicID) || !r.visible(r.peer, topicOf(m)) {
			continue
		}
		out = append(out, messageInfo(m))
	}
	return out, nil
}

type cursor struct {
	Peer     int64
	ID, Rate int
}

func (r *request) global() (any, error) {
	if r.CheckOnly {
		res, err := r.api.ChannelsCheckSearchPostsFlood(r.ctx, &tg.ChannelsCheckSearchPostsFloodRequest{Query: r.Query})
		if err != nil {
			return nil, err
		}
		return object{"free": res.QueryIsFree, "remaining": res.Remains, "wait_until": res.WaitTill, "stars": res.StarsAmount}, nil
	}
	limit := def(r.PageSize, def(r.Limit, 20))
	if r.name == "get_gif_search" {
		limit = def(r.Limit, 10)
	}
	if r.name == "list_calls" {
		limit = def(r.Limit, 50)
	}
	from, to, err := r.dates()
	if err != nil {
		return nil, err
	}
	var cur cursor
	if r.Cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(r.Cursor)
		if e != nil || len(b) > 256 || json.Unmarshal(b, &cur) != nil || cur.ID <= 0 || cur.ID > 2147483647 || cur.Peer == 0 {
			return nil, invalid
		}
	}
	var filter tg.MessagesFilterClass = &tg.InputMessagesFilterEmpty{}
	if r.name == "list_calls" {
		filter = &tg.InputMessagesFilterPhoneCalls{}
	}
	if r.name == "get_gif_search" {
		filter = &tg.InputMessagesFilterGif{}
	}
	if r.Page > 100 {
		return nil, invalid
	}
	for page := 1; ; page++ {
		var offset tg.InputPeerClass = &tg.InputPeerEmpty{}
		if cur.Peer != 0 {
			p, _, e := r.resolve(r.ctx, strconv.FormatInt(cur.Peer, 10), 0, false, false)
			if e != nil {
				return nil, e
			}
			offset = p.InputPeer()
		}
		var res tg.MessagesMessagesClass
		if r.name == "search_public_posts" {
			res, err = r.api.ChannelsSearchPosts(r.ctx, &tg.ChannelsSearchPostsRequest{Query: r.Query, OffsetRate: cur.Rate, OffsetPeer: offset, OffsetID: cur.ID, Limit: limit})
		} else {
			res, err = r.api.MessagesSearchGlobal(r.ctx, &tg.MessagesSearchGlobalRequest{Q: r.Query, Filter: filter, OffsetRate: cur.Rate, OffsetPeer: offset, OffsetID: cur.ID, Limit: limit, MinDate: from, MaxDate: to})
		}
		msgs, e := r.result(res, err)
		if e != nil {
			return nil, e
		}
		out := []object{}
		next := ""
		for _, m := range msgs {
			p, e := r.peers.ResolvePeer(r.ctx, m.GetPeerID())
			if e != nil || !r.visible(p, 0) {
				continue
			}
			if r.name == "get_gif_search" {
				if d := gifDocument(m); d != nil {
					r.gifs.Store(d.ID, d)
					out = append(out, object{"gif_id": strconv.FormatInt(d.ID, 10)})
				}
			} else {
				o := messageInfo(m)
				o["chat_name"] = cleanName(p.VisibleName())
				out = append(out, o)
			}
			if last := msgs[len(msgs)-1]; last == m {
				cur = cursor{Peer: int64(p.TDLibPeerID()), ID: m.GetID()}
				if slice, ok := res.(*tg.MessagesMessagesSlice); ok {
					cur.Rate = slice.NextRate
				}
				if len(msgs) == limit || cur.Rate != 0 {
					b, _ := json.Marshal(cur)
					next = base64.RawURLEncoding.EncodeToString(b)
				}
			}
		}
		if page >= def(r.Page, 1) || next == "" {
			return object{"results": out, "next_cursor": next}, nil
		}
	}
}
