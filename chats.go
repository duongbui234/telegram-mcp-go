package main

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/telegram/query/dialogs"
	"github.com/gotd/td/tg"
)

func peerID(p tg.PeerClass) (id constant.TDLibPeerID) {
	switch v := p.(type) {
	case *tg.PeerUser:
		id.User(v.UserID)
	case *tg.PeerChat:
		id.Chat(v.ChatID)
	case *tg.PeerChannel:
		id.Channel(v.ChannelID)
	}
	return
}

func (r *request) visible(p peers.Peer, topic int) bool {
	name, _ := p.Username()
	_, err := r.policy.check(p.TDLibPeerID(), name, topic, false, false)
	return err == nil
}

func describe(p peers.Peer) object {
	o := object{"id": p.TDLibPeerID(), "name": cleanName(p.VisibleName())}
	if name, ok := p.Username(); ok {
		o["username"] = name
	}
	switch v := p.(type) {
	case peers.User:
		o["type"] = "user"
		o["bot"] = v.Raw().Bot
	case peers.Chat:
		o["type"] = "group"
		o["members"] = v.Raw().ParticipantsCount
	case peers.Channel:
		o["type"] = "channel"
		o["supergroup"] = v.Raw().Megagroup
		o["forum"] = v.Raw().Forum
	}
	return o
}

func (r *request) details(p peers.Peer) (object, error) {
	o := describe(p)
	switch v := p.(type) {
	case peers.User:
		f, e := v.FullRaw(r.ctx)
		if e != nil {
			return nil, e
		}
		o["about"] = f.About
	case peers.Chat:
		f, e := v.FullRaw(r.ctx)
		if e != nil {
			return nil, e
		}
		o["about"] = f.About
	case peers.Channel:
		f, e := v.FullRaw(r.ctx)
		if e != nil {
			return nil, e
		}
		o["about"] = f.About
		o["members"] = f.ParticipantsCount
	}
	return o, nil
}

func (r *request) dialogs() (any, error) {
	limit := def(r.Limit, 20)
	skip := 0
	if r.name == "get_chats" {
		limit = def(r.PageSize, 20)
		skip = (def(r.Page, 1) - 1) * limit
	}
	it := dialogs.NewIterator(dialogs.QueryFunc(func(ctx context.Context, q dialogs.Request) (tg.MessagesDialogsClass, error) {
		req := &tg.MessagesGetDialogsRequest{Limit: q.Limit, OffsetID: q.OffsetID, OffsetDate: q.OffsetDate, OffsetPeer: q.OffsetPeer}
		if r.Archived != nil {
			folder := 0
			if *r.Archived {
				folder = 1
			}
			req.SetFolderID(folder)
		}
		result, e := r.api.MessagesGetDialogs(ctx, req)
		if e == nil {
			if page, ok := result.AsModified(); ok {
				e = r.peers.Apply(ctx, page.GetUsers(), page.GetChats())
			}
		}
		return result, e
	}), 100)
	out := []object{}
	for len(out) < limit && it.Next(r.ctx) {
		e := it.Value()
		d, ok := e.Dialog.(*tg.Dialog)
		if !ok {
			continue
		}
		muted := int64(d.NotifySettings.MuteUntil) > time.Now().Unix()
		if r.UnreadOnly && d.UnreadCount == 0 && !d.UnreadMark || r.UnmutedOnly && muted || r.Archived != nil && *r.Archived != (d.FolderID == 1) {
			continue
		}
		var p peers.Peer
		switch v := d.Peer.(type) {
		case *tg.PeerUser:
			if u, ok := e.Entities.User(v.UserID); ok {
				p = r.peers.User(u)
			}
		case *tg.PeerChat:
			if c, ok := e.Entities.Chat(v.ChatID); ok {
				p = r.peers.Chat(c)
			}
		case *tg.PeerChannel:
			if c, ok := e.Entities.Channel(v.ChannelID); ok {
				p = r.peers.Channel(c)
			}
		}
		if p == nil || !r.visible(p, 0) {
			continue
		}
		o := describe(p)
		typ := strings.ToLower(r.ChatType)
		if typ == "private" {
			typ = "user"
		}
		if typ != "" && typ != "all" && typ != o["type"] && !(typ == "group" && o["supergroup"] == true) && !(typ == "bot" && o["bot"] == true) {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if r.WithAbout {
			var err error
			o, err = r.details(p)
			if err != nil {
				return nil, err
			}
		}
		o["unread_count"] = d.UnreadCount
		o["archived"] = d.FolderID == 1
		o["muted"] = muted
		if flagOr(r.IncludeLastMessage, false) && e.Last != nil && peerID(e.Last.GetPeerID()) == p.TDLibPeerID() {
			o["last_message"] = object{"id": e.Last.GetID(), "date": time.Unix(int64(e.Last.GetDate()), 0).UTC().Format(time.RFC3339), "outgoing": e.Last.GetOut()}
		}
		out = append(out, o)
	}
	return out, it.Err()
}

func (r *request) chatResults(users []tg.UserClass, chats []tg.ChatClass) (any, error) {
	if err := r.peers.Apply(r.ctx, users, chats); err != nil {
		return nil, err
	}
	out := []object{}
	add := func(p peers.Peer) {
		if r.visible(p, 0) {
			out = append(out, describe(p))
		}
	}
	for _, c := range chats {
		switch v := c.(type) {
		case *tg.Channel:
			add(r.peers.Channel(v))
		case *tg.Chat:
			add(r.peers.Chat(v))
		}
	}
	for _, u := range users {
		if v, ok := u.(*tg.User); ok {
			add(r.peers.User(v))
		}
	}
	return out[:min(len(out), def(r.Limit, 100))], nil
}

func (r *request) chats() (any, error) {
	ctx, api, p := r.ctx, r.api, r.dst
	channel, isChannel := r.peer.(peers.Channel)
	switch r.name {
	case "get_chats", "list_chats":
		return r.dialogs()
	case "resolve_username", "get_chat":
		return describe(r.peer), nil
	case "get_full_chat":
		return r.details(r.peer)
	case "get_common_chats":
		u, ok := r.peer.(peers.User)
		if !ok {
			return nil, invalid
		}
		res, err := api.MessagesGetCommonChats(ctx, &tg.MessagesGetCommonChatsRequest{UserID: u.InputUser(), MaxID: r.MaxID, Limit: def(r.Limit, 100)})
		if err != nil {
			return nil, err
		}
		return r.chatResults(nil, res.GetChats())
	case "search_public_chats":
		res, err := api.ContactsSearch(ctx, &tg.ContactsSearchRequest{Q: r.Query, Limit: def(r.Limit, 20)})
		if err != nil {
			return nil, err
		}
		return r.chatResults(res.Users, res.Chats)
	case "subscribe_public_channel":
		if !isChannel {
			return nil, invalid
		}
		if _, ok := channel.Username(); !ok {
			return nil, invalid
		}
		v, err := api.ChannelsJoinChannel(ctx, &tg.ChannelsJoinChannelRequest{Channel: channel.InputChannel()})
		if err != nil {
			return nil, err
		}
		if x, ok := v.(*tg.MessagesChatInviteJoinResultOk); ok {
			return updates(x.Updates, nil)
		}
		return nil, denied
	case "archive_chat", "unarchive_chat":
		folder := 0
		if r.name == "archive_chat" {
			folder = 1
		}
		return updates(api.FoldersEditPeerFolders(ctx, []tg.InputFolderPeer{{Peer: p, FolderID: folder}}))
	case "mute_chat", "unmute_chat":
		var settings tg.InputPeerNotifySettings
		until := 0
		if r.name == "mute_chat" {
			until = math.MaxInt32
		}
		settings.SetMuteUntil(until)
		return confirmed(api.AccountUpdateNotifySettings(ctx, &tg.AccountUpdateNotifySettingsRequest{Peer: &tg.InputNotifyPeer{Peer: p}, Settings: settings}))
	case "get_message_link":
		if !isChannel {
			return nil, invalid
		}
		link, err := api.ChannelsExportMessageLink(ctx, &tg.ChannelsExportMessageLinkRequest{Channel: channel.InputChannel(), ID: r.MessageID, Thread: r.Thread})
		if err != nil {
			return nil, err
		}
		return link.Link, nil
	case "get_message_read_by":
		if _, err := r.exact(r.peer, []int{r.MessageID}); err != nil {
			return nil, err
		}
		return api.MessagesGetMessageReadParticipants(ctx, &tg.MessagesGetMessageReadParticipantsRequest{Peer: p, MsgID: r.MessageID})
	case "list_topics":
		result, err := api.MessagesGetForumTopics(ctx, &tg.MessagesGetForumTopicsRequest{Peer: p, Q: r.SearchQuery, Limit: def(r.Limit, 200), OffsetTopic: r.OffsetTopic})
		if err != nil {
			return nil, err
		}
		out := []object{}
		for _, t := range result.Topics {
			if v, ok := t.(*tg.ForumTopic); ok && r.visible(r.peer, v.ID) {
				out = append(out, object{"id": v.ID, "title": cleanName(v.Title), "closed": v.Closed, "hidden": v.Hidden, "unread_count": v.UnreadCount, "top_message": v.TopMessage, "icon_emoji_id": strconv.FormatInt(v.IconEmojiID, 10)})
			}
		}
		return out, nil
	case "list_forum_topic_icons":
		result, err := api.MessagesGetStickerSet(ctx, &tg.MessagesGetStickerSetRequest{Stickerset: &tg.InputStickerSetEmojiDefaultTopicIcons{}})
		if err != nil {
			return nil, err
		}
		out := []object{}
		if set, ok := result.AsModified(); ok {
			for _, pack := range set.Packs {
				for _, id := range pack.Documents {
					out = append(out, object{"emoji": pack.Emoticon, "icon_emoji_id": strconv.FormatInt(id, 10)})
				}
			}
		}
		return out, nil
	case "mark_topic_as_read":
		if !isChannel || !channel.Raw().Forum {
			return nil, invalid
		}
		result, err := api.MessagesGetForumTopicsByID(ctx, &tg.MessagesGetForumTopicsByIDRequest{Peer: p, Topics: []int{r.TopicID}})
		if err != nil {
			return nil, err
		}
		for _, item := range result.Topics {
			if topic, ok := item.(*tg.ForumTopic); ok && topic.ID == r.TopicID && topic.TopMessage > 0 {
				return confirmed(api.MessagesReadDiscussion(ctx, &tg.MessagesReadDiscussionRequest{Peer: p, MsgID: r.TopicID, ReadMaxID: topic.TopMessage}))
			}
		}
		return nil, invalid
	case "enable_forum_topics":
		if !isChannel {
			return nil, invalid
		}
		return updates(api.ChannelsToggleForum(ctx, &tg.ChannelsToggleForumRequest{Channel: channel.InputChannel(), Enabled: true, Tabs: flagOr(r.Tabs, true)}))
	case "create_forum_topic", "edit_forum_topic":
		icon, err := strconv.ParseInt(def(string(r.IconEmojiID), "0"), 10, 64)
		if err != nil || icon < 0 {
			return nil, invalid
		}
		if r.name == "create_forum_topic" {
			return updates(api.MessagesCreateForumTopic(ctx, &tg.MessagesCreateForumTopicRequest{Peer: p, Title: r.Title, IconColor: r.IconColor, IconEmojiID: icon, RandomID: randomID()}))
		}
		req := &tg.MessagesEditForumTopicRequest{Peer: p, TopicID: r.TopicID, Title: r.Title}
		if r.Closed != nil {
			req.SetClosed(*r.Closed)
		}
		if r.Hidden != nil {
			req.SetHidden(*r.Hidden)
		}
		if r.IconEmojiID != "" {
			req.SetIconEmojiID(icon)
		}
		return updates(api.MessagesEditForumTopic(ctx, req))
	case "delete_forum_topic":
		return finishHistory(func() (*tg.MessagesAffectedHistory, error) {
			return api.MessagesDeleteTopicHistory(ctx, &tg.MessagesDeleteTopicHistoryRequest{Peer: p, TopMsgID: r.TopicID})
		})
	}
	return nil, invalid
}

func finishHistory(call func() (*tg.MessagesAffectedHistory, error)) (any, error) {
	for {
		result, err := call()
		if err != nil {
			return nil, err
		}
		if result.Offset == 0 {
			return nil, nil
		}
	}
}
