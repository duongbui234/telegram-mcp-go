package main

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

var shortcutName = regexp.MustCompile(`^[\p{L}\p{N}_]{1,32}$`)

func (r *request) quick() (any, error) {
	res, e := r.api.MessagesGetQuickReplies(r.ctx, 0)
	if e != nil {
		return nil, e
	}
	list, ok := res.AsModified()
	if !ok {
		return nil, invalid
	}
	if r.name == "get_quick_replies" {
		texts := map[int]string{}
		for _, m := range list.Messages {
			if v, ok := m.(*tg.Message); ok {
				texts[v.ID] = cleanText(v.Message)
			}
		}
		out := []object{}
		for _, s := range list.QuickReplies {
			out = append(out, object{"shortcut": s.Shortcut, "shortcut_id": s.ShortcutID, "message_id": s.TopMessage, "count": s.Count, "text": texts[s.TopMessage]})
		}
		return out, nil
	}
	name := strings.TrimLeft(r.Shortcut, "/")
	if !shortcutName.MatchString(name) {
		return nil, invalid
	}
	text, ents, e := r.format(r.Message)
	if e != nil || strings.TrimSpace(text) == "" {
		return nil, invalid
	}
	for _, s := range list.QuickReplies {
		if s.Shortcut != name {
			continue
		}
		if s.Count != 1 || s.TopMessage <= 0 {
			return nil, actionError("A multi-message shortcut cannot be replaced.")
		}
		return updates(r.api.MessagesEditMessage(r.ctx, &tg.MessagesEditMessageRequest{Peer: &tg.InputPeerSelf{}, ID: s.TopMessage, QuickReplyShortcutID: s.ShortcutID, Message: text, Entities: ents}))
	}
	return updates(r.api.MessagesSendMessage(r.ctx, &tg.MessagesSendMessageRequest{Peer: &tg.InputPeerSelf{}, RandomID: randomID(), QuickReplyShortcut: &tg.InputQuickReplyShortcut{Shortcut: name}, Message: text, Entities: ents}))
}

func (r *request) communities() (any, error) {
	res, e := r.api.CommunitiesGetJoinedCommunities(r.ctx)
	if e != nil {
		return nil, e
	}
	out := []object{}
	hidden := 0
	query := strings.TrimSpace(string(r.Community))
	var target *tg.Community
	var result object
	for _, item := range res.GetChats() {
		c, ok := item.(*tg.Community)
		if !ok {
			continue
		}
		var id constant.TDLibPeerID
		id.Channel(c.ID)
		if _, e = r.policy.check(id, "", 0, false, false); e != nil {
			hidden++
			continue
		}
		row := object{"id": id, "title": cleanName(c.Title), "creator": c.Creator, "date": c.Date}
		out = append(out, row)
		bare := strconv.FormatInt(c.ID, 10)
		if r.name == "get_community_chats" && (query == bare || query == strconv.FormatInt(int64(id), 10) || query == "-100"+bare || strings.EqualFold(query, c.Title)) {
			if target != nil {
				return nil, actionError("Multiple communities match. Use the marked community ID.")
			}
			target = c
			result = row
		}
	}
	if r.name == "list_communities" {
		return object{"count": len(out), "communities": out, "privacy_skipped": hidden}, nil
	}
	if target == nil || target.AccessHash == 0 {
		return nil, denied
	}
	v, e := r.api.CommunitiesGetParticipantJoinedChats(r.ctx, &tg.CommunitiesGetParticipantJoinedChatsRequest{Community: &tg.InputChannel{ChannelID: target.ID, AccessHash: target.AccessHash}, Participant: &tg.InputPeerSelf{}})
	if e != nil {
		return nil, e
	}
	if e = r.peers.Apply(r.ctx, v.Users, v.Chats); e != nil {
		return nil, e
	}
	chats := []object{}
	hidden = 0
	for _, item := range v.Chats {
		var p peers.Peer
		switch c := item.(type) {
		case *tg.Chat:
			p = r.peers.Chat(c)
		case *tg.Channel:
			p = r.peers.Channel(c)
		default:
			continue
		}
		if p.ID() == target.ID {
			continue
		}
		if !r.visible(p, 0) {
			hidden++
			continue
		}
		row := describe(p)
		role := "unknown"
		if slices.Contains(v.CreatorChatIDs, p.ID()) {
			role = "creator"
		} else if slices.Contains(v.JoinedChatIDs, p.ID()) {
			role = "member"
		}
		row["role_in_community"] = role
		chats = append(chats, row)
	}
	result["chats"] = chats
	result["privacy_skipped"] = hidden
	return result, nil
}

func (r *request) stats() (any, error) {
	channel, ok := r.peer.(peers.Channel)
	if !ok {
		return nil, invalid
	}
	ctx, api := r.ctx, r.api
	full, e := api.ChannelsGetFullChannel(ctx, channel.InputChannel())
	if e != nil {
		return nil, e
	}
	f, ok := full.FullChat.(*tg.ChannelFull)
	if !ok || !f.CanViewStats {
		return nil, denied
	}
	if f.StatsDC > 0 && f.StatsDC != r.client.Config().ThisDC {
		conn, e := r.client.DC(ctx, f.StatsDC, 1)
		if e != nil {
			return nil, e
		}
		defer conn.Close()
		api = tg.NewClient(conn)
	}
	result := object{"chat_id": channel.TDLibPeerID()}
	graphs := map[string]tg.StatsGraphClass{}
	names := r.Graphs
	if r.name == "get_message_stats" {
		if channel.Raw().Megagroup {
			return nil, invalid
		}
		v, e := api.StatsGetMessageStats(ctx, &tg.StatsGetMessageStatsRequest{Channel: channel.InputChannel(), MsgID: r.MessageID})
		if e != nil {
			return nil, e
		}
		result["message_id"] = r.MessageID
		graphs = map[string]tg.StatsGraphClass{"views": v.ViewsGraph, "reactions_by_emotion": v.ReactionsByEmotionGraph}
		names = []string{"views", "reactions_by_emotion"}
	} else if channel.Raw().Megagroup {
		v, e := api.StatsGetMegagroupStats(ctx, &tg.StatsGetMegagroupStatsRequest{Channel: channel.InputChannel()})
		if e != nil {
			return nil, e
		}
		result["period"] = v.Period
		result["members"] = v.Members
		result["messages"] = v.Messages
		result["viewers"] = v.Viewers
		result["posters"] = v.Posters
		result["top_posters"] = v.TopPosters
		result["top_admins"] = v.TopAdmins
		result["top_inviters"] = v.TopInviters
		graphs = map[string]tg.StatsGraphClass{"growth": v.GrowthGraph, "members": v.MembersGraph, "new_members_by_source": v.NewMembersBySourceGraph, "languages": v.LanguagesGraph, "messages": v.MessagesGraph, "actions": v.ActionsGraph, "top_hours": v.TopHoursGraph, "weekdays": v.WeekdaysGraph}
		if names == nil {
			names = []string{"growth", "members", "messages"}
		}
	} else {
		v, e := api.StatsGetBroadcastStats(ctx, &tg.StatsGetBroadcastStatsRequest{Channel: channel.InputChannel()})
		if e != nil {
			return nil, e
		}
		result["period"] = v.Period
		result["followers"] = v.Followers
		result["views_per_post"] = v.ViewsPerPost
		result["shares_per_post"] = v.SharesPerPost
		result["reactions_per_post"] = v.ReactionsPerPost
		result["enabled_notifications"] = v.EnabledNotifications
		result["recent_posts_interactions"] = v.RecentPostsInteractions
		result["views_per_story"] = v.ViewsPerStory
		result["shares_per_story"] = v.SharesPerStory
		result["reactions_per_story"] = v.ReactionsPerStory
		graphs = map[string]tg.StatsGraphClass{"growth": v.GrowthGraph, "followers": v.FollowersGraph, "mute": v.MuteGraph, "top_hours": v.TopHoursGraph, "interactions": v.InteractionsGraph, "iv_interactions": v.IvInteractionsGraph, "views_by_source": v.ViewsBySourceGraph, "new_followers_by_source": v.NewFollowersBySourceGraph, "languages": v.LanguagesGraph, "reactions_by_emotion": v.ReactionsByEmotionGraph, "story_interactions": v.StoryInteractionsGraph, "story_reactions_by_emotion": v.StoryReactionsByEmotionGraph}
		if names == nil {
			names = []string{"growth", "followers", "mute", "interactions"}
		}
	}
	result["available_graphs"] = slices.Sorted(maps.Keys(graphs))
	data := object{}
	for _, name := range names {
		g, ok := graphs[name]
		if !ok {
			return nil, invalid
		}
		if _, done := data[name]; done {
			continue
		}
		if pending, ok := g.(*tg.StatsGraphAsync); ok {
			g, e = api.StatsLoadAsyncGraph(ctx, &tg.StatsLoadAsyncGraphRequest{Token: pending.Token})
			if e != nil {
				data[name] = object{"error": safeError(r.name, e)}
				continue
			}
		}
		if graph, ok := g.(*tg.StatsGraph); ok && json.Valid([]byte(graph.JSON.Data)) {
			data[name] = json.RawMessage(graph.JSON.Data)
		} else {
			data[name] = object{"error": "Graph unavailable"}
		}
	}
	result["graphs"] = data
	return result, nil
}

var packName = regexp.MustCompile(`^(?:(?:https?://)?t\.me/(?:addemoji|addstickers)/|tg://(?:addemoji|addstickers)\?set=)?([a-zA-Z0-9_]+)/*$`)

func packInfo(set tg.StickerSet) object {
	return object{"id": strconv.FormatInt(set.ID, 10), "short_name": set.ShortName, "title": cleanName(set.Title), "count": set.Count}
}
func (r *request) emoji() (any, error) {
	ctx, api := r.ctx, r.api
	switch r.name {
	case "preview_custom_emoji":
		id, e := strconv.ParseInt(string(r.DocumentID), 10, 64)
		if e != nil || id <= 0 {
			return nil, invalid
		}
		docs, e := api.MessagesGetCustomEmojiDocuments(ctx, []int64{id})
		if e != nil {
			return nil, e
		}
		for _, item := range docs {
			if d, ok := item.(*tg.Document); ok && d.ID == id {
				return r.previewEmoji(d)
			}
		}
		return nil, invalid
	case "get_custom_emoji_pack":
		parts := packName.FindStringSubmatch(strings.TrimSpace(r.Pack))
		if parts == nil {
			return nil, invalid
		}
		res, e := api.MessagesGetStickerSet(ctx, &tg.MessagesGetStickerSetRequest{Stickerset: &tg.InputStickerSetShortName{ShortName: parts[1]}})
		if e != nil {
			return nil, e
		}
		pack, ok := res.AsModified()
		if !ok {
			return nil, invalid
		}
		fallback := map[int64]string{}
		for _, p := range pack.Packs {
			for _, id := range p.Documents {
				fallback[id] = p.Emoticon
			}
		}
		rows := []object{}
		for _, item := range pack.Documents {
			d, ok := item.(*tg.Document)
			if !ok {
				continue
			}
			row := object{"document_id": strconv.FormatInt(d.ID, 10), "emoji": fallback[d.ID], "mime_type": d.MimeType}
			for _, attr := range d.Attributes {
				switch v := attr.(type) {
				case *tg.DocumentAttributeCustomEmoji:
					row["emoji"] = v.Alt
					row["free"] = v.Free
				case *tg.DocumentAttributeSticker:
					row["emoji"] = v.Alt
				}
			}
			rows = append(rows, row)
		}
		result := packInfo(pack.Set)
		result["emojis"] = rows
		return result, nil
	}
	list := []object{}
	var covered []tg.StickerSetCoveredClass
	switch {
	case strings.TrimSpace(r.Query) != "":
		res, e := api.MessagesSearchEmojiStickerSets(ctx, &tg.MessagesSearchEmojiStickerSetsRequest{Q: r.Query})
		if e != nil {
			return nil, e
		}
		if v, ok := res.AsModified(); ok {
			covered = v.Sets
		}
	case r.Featured:
		res, e := api.MessagesGetFeaturedEmojiStickers(ctx, 0)
		if e != nil {
			return nil, e
		}
		if v, ok := res.AsModified(); ok {
			covered = v.Sets
		}
	default:
		res, e := api.MessagesGetEmojiStickers(ctx, 0)
		if e != nil {
			return nil, e
		}
		if v, ok := res.AsModified(); ok {
			for _, s := range v.Sets {
				list = append(list, packInfo(s))
			}
		}
	}
	for _, s := range covered {
		list = append(list, packInfo(s.GetSet()))
	}
	return list[:min(len(list), def(r.Limit, 50))], nil
}
