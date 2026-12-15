package main

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gotd/td/telegram/message/entity"
	"github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/telegram/message/markdown"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

func units(s string) int { return len(utf16.Encode([]rune(s))) }

func (r *request) format(text string) (string, []tg.MessageEntityClass, error) {
	var b entity.Builder
	var ents []tg.MessageEntityClass
	var err error
	switch strings.ToLower(r.ParseMode) {
	case "", "plain", "none":
	case "html":
		err = html.HTML(strings.NewReader(text), &b, html.Options{UserResolver: r.peers.UserResolveHook(r.ctx)})
		text, ents = b.Complete()
	case "markdown", "md":
		err = markdown.Markdown(strings.NewReader(text), &b, markdown.Options{UserResolver: r.peers.UserResolveHook(r.ctx)})
		text, ents = b.Complete()
	default:
		return "", nil, invalid
	}
	if err != nil || units(text) > 4096 {
		return "", nil, invalid
	}
	if s := r.FormatDate; s != "" {
		pos := strings.Index(text, s)
		if pos < 0 || len(ents) > 0 {
			return "", nil, invalid
		}
		date, clock, has := strings.Cut(s, " ")
		if strings.Count(date, "/") == 1 {
			date += "/" + strconv.Itoa(time.Now().Year())
		}
		layout := "2/1/2006"
		if has {
			layout += " 15:04"
			date += " " + clock
		}
		t, e := time.ParseInLocation(layout, date, time.Local)
		if e != nil || t.Unix() < 0 || t.Unix() > math.MaxInt32 {
			return "", nil, invalid
		}
		ents = append(ents, &tg.MessageEntityFormattedDate{Offset: units(text[:pos]), Length: units(s), Date: int(t.Unix()), ShortDate: true, ShortTime: has})
	}
	for _, item := range r.CustomEmojis {
		id, e := strconv.ParseInt(string(item.ID), 10, 64)
		if e != nil || id <= 0 || item.Emoji == "" || !strings.Contains(text, item.Emoji) {
			return "", nil, invalid
		}
		for start := 0; start < len(text); {
			i := strings.Index(text[start:], item.Emoji)
			if i < 0 {
				break
			}
			start += i
			ents = append(ents, &tg.MessageEntityCustomEmoji{Offset: units(text[:start]), Length: units(item.Emoji), DocumentID: id})
			start += len(item.Emoji)
		}
	}
	return text, ents, nil
}

func (r *request) reply(id int) (tg.InputReplyToClass, error) {
	if id == 0 && r.TopicID == 0 {
		return nil, nil
	}
	if id > 0 {
		msgs, err := r.exact(r.peer, []int{id})
		if err != nil {
			return nil, err
		}
		if r.TopicID != 0 && topicOf(msgs[0]) != r.TopicID {
			return nil, denied
		}
	}
	return &tg.InputReplyToMessage{ReplyToMsgID: def(id, r.TopicID), TopMsgID: r.TopicID}, nil
}

func (r *request) text() (any, error) {
	s := r.Message
	switch r.name {
	case "reply_to_message":
		s = r.Text
		r.ReplyTo = r.MessageID
	case "edit_message":
		s = r.NewText
	case "save_draft":
		r.ReplyTo = r.ReplyToMsgID
	}
	msg, ents, err := r.format(s)
	if err != nil || r.name != "clear_draft" && strings.TrimSpace(msg) == "" {
		return nil, invalid
	}
	reply, err := r.reply(r.ReplyTo)
	if err != nil {
		return nil, err
	}
	switch r.name {
	case "save_draft", "clear_draft":
		return confirmed(r.api.MessagesSaveDraft(r.ctx, &tg.MessagesSaveDraftRequest{Peer: r.dst, Message: msg, ReplyTo: reply, Entities: ents, NoWebpage: r.NoWebpage}))
	case "edit_message":
		if _, err := r.one(r.MessageID); err != nil {
			return nil, err
		}
		return updates(r.api.MessagesEditMessage(r.ctx, &tg.MessagesEditMessageRequest{Peer: r.dst, ID: r.MessageID, Message: msg, Entities: ents}))
	}
	schedule, err := r.schedule()
	if err != nil {
		return nil, err
	}
	return updates(r.api.MessagesSendMessage(r.ctx, &tg.MessagesSendMessageRequest{Peer: r.dst, Message: msg, Entities: ents, ReplyTo: reply, Silent: r.Silent, ScheduleDate: schedule, RandomID: randomID()}))
}

func (r *request) sendAs() (tg.InputPeerClass, error) {
	p, _, err := r.resolve(r.ctx, string(r.SendAs), 0, false, false)
	if err != nil {
		return nil, err
	}
	return p.InputPeer(), nil
}

func (r *request) forward() (any, error) {
	src, _, err := r.resolve(r.ctx, string(r.FromChatID), 0, false, false)
	if err != nil {
		return nil, err
	}
	ids := r.MessageIDs
	if len(ids) == 0 {
		ids = []int{r.MessageID}
	}
	msgs, err := r.exact(src, ids)
	if err != nil {
		return nil, err
	}
	if len(ids) == 1 && r.name == "forward_message" && flagOr(r.ExpandAlbum, true) {
		if m, ok := msgs[0].(*tg.Message); ok && m.GroupedID != 0 {
			around, e := r.result(r.api.MessagesGetHistory(r.ctx, &tg.MessagesGetHistoryRequest{Peer: src.InputPeer(), OffsetID: m.ID, AddOffset: -10, Limit: 21}))
			if e != nil {
				return nil, e
			}
			for _, v := range around {
				if n, ok := v.(*tg.Message); ok && peerID(n.PeerID) == src.TDLibPeerID() && n.GroupedID == m.GroupedID && n.ID != m.ID {
					ids = append(ids, n.ID)
				}
			}
			slices.Sort(ids)
		}
	}
	schedule, err := r.schedule()
	if err != nil {
		return nil, err
	}
	req := &tg.MessagesForwardMessagesRequest{FromPeer: src.InputPeer(), ToPeer: r.dst, ID: ids, Silent: r.Silent, DropAuthor: r.DropAuthor || r.DropMediaCaptions, DropMediaCaptions: r.DropMediaCaptions, TopMsgID: r.TopicID, ScheduleDate: schedule}
	for range ids {
		req.RandomID = append(req.RandomID, randomID())
	}
	if r.SendAs != "" {
		req.SendAs, err = r.sendAs()
		if err != nil {
			return nil, err
		}
	}
	return updates(r.api.MessagesForwardMessages(r.ctx, req))
}

func (r *request) deleteMessages() (any, error) {
	ids := r.MessageIDs
	if r.name == "delete_message" {
		ids = []int{r.MessageID}
	}
	if len(ids) > 10000 {
		return nil, invalid
	}
	for batch := range slices.Chunk(ids, 100) {
		if _, err := r.exact(r.peer, batch); err != nil {
			return nil, err
		}
	}
	count := 0
	for batch := range slices.Chunk(ids, 100) {
		var err error
		if c, ok := r.peer.(peers.Channel); ok {
			if !flagOr(r.Revoke, true) {
				return nil, invalid
			}
			_, err = r.api.ChannelsDeleteMessages(r.ctx, &tg.ChannelsDeleteMessagesRequest{Channel: c.InputChannel(), ID: batch})
		} else {
			_, err = r.api.MessagesDeleteMessages(r.ctx, &tg.MessagesDeleteMessagesRequest{Revoke: flagOr(r.Revoke, true), ID: batch})
		}
		if err != nil {
			if count > 0 {
				return object{"deleted": count, "complete": false, "error": safeError(r.name, err)}, nil
			}
			return nil, err
		}
		count += len(batch)
	}
	return object{"deleted": count, "complete": true}, nil
}

func (r *request) dialog(p peers.Peer) (*tg.Dialog, error) {
	res, e := r.api.MessagesGetPeerDialogs(r.ctx, []tg.InputDialogPeerClass{&tg.InputDialogPeer{Peer: p.InputPeer()}})
	if e != nil {
		return nil, e
	}
	for _, d := range res.Dialogs {
		if v, ok := d.(*tg.Dialog); ok && peerID(v.Peer) == p.TDLibPeerID() {
			return v, nil
		}
	}
	return nil, invalid
}

func (r *request) mark() (any, error) {
	boundary := 0
	c, channel := r.peer.(peers.Channel)
	if r.name == "mark_messages_read" {
		if channel && c.Raw().Forum {
			return nil, invalid
		}
		msgs, err := r.exact(r.peer, r.MessageIDs)
		if err != nil {
			return nil, err
		}
		for _, m := range msgs {
			if m.GetOut() {
				return nil, invalid
			}
		}
		d, err := r.dialog(r.peer)
		if err != nil {
			return nil, err
		}
		boundary = slices.Max(r.MessageIDs)
		if boundary <= d.ReadInboxMaxID {
			return "Already read", nil
		}
		offset := boundary
		for offset > d.ReadInboxMaxID {
			page, err := r.result(r.api.MessagesGetHistory(r.ctx, &tg.MessagesGetHistoryRequest{Peer: r.dst, OffsetID: offset, MinID: d.ReadInboxMaxID, Limit: 100}))
			if err != nil {
				return nil, err
			}
			if len(page) == 0 {
				break
			}
			for _, m := range page {
				if peerID(m.GetPeerID()) != r.peer.TDLibPeerID() || m.GetID() >= offset {
					return nil, invalid
				}
				if !m.GetOut() && m.GetID() > d.ReadInboxMaxID && !slices.Contains(r.MessageIDs, m.GetID()) {
					return nil, denied
				}
				offset = m.GetID()
			}
		}
		if r.DryRun {
			return object{"dry_run": true, "max_id": boundary}, nil
		}
	}
	if channel {
		return confirmed(r.api.ChannelsReadHistory(r.ctx, &tg.ChannelsReadHistoryRequest{Channel: c.InputChannel(), MaxID: boundary}))
	}
	_, err := r.api.MessagesReadHistory(r.ctx, &tg.MessagesReadHistoryRequest{Peer: r.dst, MaxID: boundary})
	return nil, err
}

func (r *request) messages() (any, error) {
	api, ctx, p := r.api, r.ctx, r.dst
	switch r.name {
	case "search_global", "search_public_posts":
		return r.global()
	case "list_calls":
		if p == nil {
			return r.global()
		}
		return r.history()
	case "get_messages", "get_history", "get_pinned_messages", "get_scheduled_messages", "list_messages", "get_message_context", "search_messages":
		return r.history()
	case "send_message", "send_scheduled_message", "edit_message", "reply_to_message", "save_draft", "clear_draft":
		return r.text()
	case "forward_message", "forward_messages":
		return r.forward()
	case "delete_message", "delete_messages_bulk":
		return r.deleteMessages()
	case "mark_as_read", "mark_messages_read":
		return r.mark()
	case "delete_scheduled_message":
		return updates(api.MessagesDeleteScheduledMessages(ctx, &tg.MessagesDeleteScheduledMessagesRequest{Peer: p, ID: r.MessageIDs}))
	case "delete_chat_history":
		return finishHistory(func() (*tg.MessagesAffectedHistory, error) {
			return api.MessagesDeleteHistory(ctx, &tg.MessagesDeleteHistoryRequest{Peer: p, MaxID: int(r.MaxID), Revoke: flagOr(r.Revoke, false), JustClear: true})
		})
	case "report_spam":
		return confirmed(api.MessagesReportSpam(ctx, p))
	case "pin_message", "unpin_message":
		if _, e := r.exact(r.peer, []int{r.MessageID}); e != nil {
			return nil, e
		}
		return updates(api.MessagesUpdatePinnedMessage(ctx, &tg.MessagesUpdatePinnedMessageRequest{Peer: p, Silent: !r.Notify, Unpin: r.name == "unpin_message", ID: r.MessageID}))
	case "unpin_all_messages":
		return finishHistory(func() (*tg.MessagesAffectedHistory, error) {
			return api.MessagesUnpinAllMessages(ctx, &tg.MessagesUnpinAllMessagesRequest{Peer: p})
		})
	case "send_typing":
		req := &tg.MessagesSetTypingRequest{Peer: p, TopMsgID: r.TopicID, Action: &tg.SendMessageTypingAction{}}
		for left := time.Duration(def(r.Seconds, 5) * float64(time.Second)); left > 0; left -= 4 * time.Second {
			if _, e := confirmed(api.MessagesSetTyping(ctx, req)); e != nil {
				return nil, e
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(min(left, 4*time.Second)):
			}
		}
		req.Action = &tg.SendMessageCancelAction{}
		return confirmed(api.MessagesSetTyping(ctx, req))
	case "get_drafts":
		res, err := api.MessagesGetAllDrafts(ctx)
		if err != nil {
			return nil, err
		}
		if v, ok := res.(*tg.Updates); ok {
			if err = r.peers.Apply(ctx, v.Users, v.Chats); err != nil {
				return nil, err
			}
		}
		out := []object{}
		for _, u := range unpack(res) {
			if v, ok := u.(*tg.UpdateDraftMessage); ok {
				peer, e := r.peers.ResolvePeer(ctx, v.Peer)
				if e != nil || !r.visible(peer, v.TopMsgID) {
					continue
				}
				if d, ok := v.Draft.(*tg.DraftMessage); ok {
					out = append(out, object{"chat_id": peer.TDLibPeerID(), "topic_id": v.TopMsgID, "message": cleanText(d.Message), "date": d.Date})
				}
			}
		}
		return out, nil
	case "get_send_as":
		res, e := api.ChannelsGetSendAs(ctx, &tg.ChannelsGetSendAsRequest{Peer: p})
		if e != nil {
			return nil, e
		}
		if e = r.peers.Apply(ctx, res.Users, res.Chats); e != nil {
			return nil, e
		}
		out := []object{}
		for _, v := range res.Peers {
			if q, e := r.peers.ResolvePeer(ctx, v.Peer); e == nil && r.visible(q, 0) {
				out = append(out, describe(q))
			}
		}
		return out, nil
	case "set_default_send_as":
		send, e := r.sendAs()
		if e != nil {
			return nil, e
		}
		return confirmed(api.MessagesSaveDefaultSendAs(ctx, &tg.MessagesSaveDefaultSendAsRequest{Peer: p, SendAs: send}))
	case "list_inline_buttons", "press_inline_button", "prolong_web_view":
		return r.buttons()
	case "create_poll", "vote_poll", "send_reaction", "remove_reaction", "get_message_reactions":
		return r.interact()
	case "export_chat_history", "export_unread_messages":
		return r.export()
	}
	return nil, invalid
}
