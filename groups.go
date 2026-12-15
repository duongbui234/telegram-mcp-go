package main

import (
	"math"
	"regexp"
	"slices"
	"strconv"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

var invitePattern = regexp.MustCompile("^(?:https?://(?:t\\.me|telegram\\.me)/(?:joinchat/|\\+))?([a-zA-Z0-9_-]+)$")

func (r *request) join() (any, error) {
	token := invitePattern.FindStringSubmatch(def(r.Hash, r.Link))
	if token == nil {
		return nil, invalid
	}
	check, e := r.api.MessagesCheckChatInvite(r.ctx, token[1])
	if e != nil {
		return nil, e
	}
	var known tg.ChatClass
	switch v := check.(type) {
	case *tg.ChatInviteAlready:
		known = v.Chat
	case *tg.ChatInvitePeek:
		known = v.Chat
	}
	if known != nil {
		var p peers.Peer
		switch c := known.(type) {
		case *tg.Chat:
			p = r.peers.Chat(c)
		case *tg.Channel:
			p = r.peers.Channel(c)
		default:
			return nil, denied
		}
		if !r.visible(p, 0) {
			return nil, denied
		}
		if _, ok := check.(*tg.ChatInviteAlready); ok {
			return object{"already_member": true, "chat": describe(p)}, nil
		}
	} else if len(r.policy.allow) > 0 {
		return nil, denied
	}
	res, e := r.api.MessagesImportChatInvite(r.ctx, token[1])
	if e != nil {
		return nil, e
	}
	if v, ok := res.(*tg.MessagesChatInviteJoinResultOk); ok {
		return r.groupResult(v.Updates, nil)
	}
	return nil, actionError("Telegram requires an additional step to join.")
}

func (r *request) groupResult(res tg.UpdatesClass, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	if v, ok := res.(interface{ GetChats() []tg.ChatClass }); ok {
		return r.chatResults(nil, v.GetChats())
	}
	return updates(res, nil)
}

func (r *request) invite() (any, error) {
	if len(r.UserIDs) == 0 || len(r.UserIDs) > 200 {
		return nil, invalid
	}
	users, e := r.users(r.UserIDs)
	if e != nil {
		return nil, e
	}
	var res *tg.MessagesInvitedUsers
	if r.name == "create_group" {
		res, e = r.api.MessagesCreateChat(r.ctx, &tg.MessagesCreateChatRequest{Title: r.Title, Users: users})
	} else {
		switch p := r.peer.(type) {
		case peers.Channel:
			res, e = r.api.ChannelsInviteToChannel(r.ctx, &tg.ChannelsInviteToChannelRequest{Channel: p.InputChannel(), Users: users})
		case peers.Chat:
			added := 0
			for _, u := range users {
				v, err := r.api.MessagesAddChatUser(r.ctx, &tg.MessagesAddChatUserRequest{ChatID: p.ID(), UserID: u})
				if err != nil {
					if added == 0 {
						return nil, err
					}
					return object{"complete": false, "added": added, "error": safeError(r.name, err)}, nil
				}
				if len(v.MissingInvitees) == 0 {
					added++
				}
			}
			return object{"added": added, "complete": added == len(users)}, nil
		default:
			return nil, invalid
		}
	}
	if e != nil {
		return nil, e
	}
	v, e := r.groupResult(res.Updates, nil)
	if e != nil {
		return nil, e
	}
	return object{"result": v, "missing": len(res.MissingInvitees)}, nil
}

func (r *request) groups() (any, error) {
	api, ctx := r.api, r.ctx
	switch r.name {
	case "create_group", "invite_to_group":
		return r.invite()
	case "create_channel":
		return r.groupResult(api.ChannelsCreateChannel(ctx, &tg.ChannelsCreateChannelRequest{Title: r.Title, About: str(r.About), Megagroup: r.Megagroup, Broadcast: !r.Megagroup}))
	case "join_chat_by_link", "import_chat_invite":
		return r.join()
	}
	ch, channel := r.peer.(peers.Channel)
	basic, group := r.peer.(peers.Chat)
	if !group && !channel {
		return nil, invalid
	}
	switch r.name {
	case "leave_chat":
		if channel {
			return updates(api.ChannelsLeaveChannel(ctx, ch.InputChannel()))
		}
		return updates(api.MessagesDeleteChatUser(ctx, &tg.MessagesDeleteChatUserRequest{ChatID: basic.ID(), UserID: &tg.InputUserSelf{}}))
	case "upgrade_group_to_supergroup":
		if !group {
			return nil, invalid
		}
		return r.groupResult(api.MessagesMigrateChat(ctx, basic.ID()))
	case "edit_chat_title":
		if channel {
			return updates(api.ChannelsEditTitle(ctx, &tg.ChannelsEditTitleRequest{Channel: ch.InputChannel(), Title: r.Title}))
		}
		return updates(api.MessagesEditChatTitle(ctx, &tg.MessagesEditChatTitleRequest{ChatID: basic.ID(), Title: r.Title}))
	case "edit_chat_about":
		if r.About == nil {
			return nil, invalid
		}
		return confirmed(api.MessagesEditChatAbout(ctx, &tg.MessagesEditChatAboutRequest{Peer: r.dst, About: *r.About}))
	case "edit_chat_photo", "delete_chat_photo":
		var photo tg.InputChatPhotoClass = &tg.InputChatPhotoEmpty{}
		if r.name == "edit_chat_photo" {
			file, e := r.photoUpload()
			if e != nil {
				return nil, e
			}
			photo = &tg.InputChatUploadedPhoto{File: file}
		}
		if channel {
			return updates(api.ChannelsEditPhoto(ctx, &tg.ChannelsEditPhotoRequest{Channel: ch.InputChannel(), Photo: photo}))
		}
		return updates(api.MessagesEditChatPhoto(ctx, &tg.MessagesEditChatPhotoRequest{ChatID: basic.ID(), Photo: photo}))
	case "set_default_chat_permissions":
		if r.UntilDate < 0 || r.UntilDate > math.MaxInt32 {
			return nil, invalid
		}
		ban := tg.ChatBannedRights{
			SendMessages: !flagOr(r.SendMessages, true),
			SendMedia:    !flagOr(r.SendMedia, true),
			SendStickers: !flagOr(r.SendStickers, true),
			SendGifs:     !flagOr(r.SendGifs, true),
			SendGames:    !flagOr(r.SendGames, true),
			SendInline:   !flagOr(r.SendInline, true),
			EmbedLinks:   !flagOr(r.EmbedLinks, true),
			SendPolls:    !flagOr(r.SendPolls, true),
			ChangeInfo:   !flagOr(r.ChangeInfo, false),
			InviteUsers:  !flagOr(r.InviteUsers, true),
			PinMessages:  !flagOr(r.PinMessages, false),
			UntilDate:    r.UntilDate,
		}
		return updates(api.MessagesEditChatDefaultBannedRights(ctx, &tg.MessagesEditChatDefaultBannedRightsRequest{Peer: r.dst, BannedRights: ban}))
	case "toggle_slow_mode":
		if !channel || !ch.Raw().Megagroup || !slices.Contains([]float64{0, 10, 30, 60, 300, 900, 3600}, r.Seconds) {
			return nil, invalid
		}
		return updates(api.ChannelsToggleSlowMode(ctx, &tg.ChannelsToggleSlowModeRequest{Channel: ch.InputChannel(), Seconds: int(r.Seconds)}))
	case "get_participants", "get_admins", "get_member_admin_status", "get_banned_users":
		return r.members()
	case "promote_admin", "demote_admin", "edit_admin_rights", "ban_user", "unban_user", "remove_user":
		return r.changeMember()
	case "get_recent_actions":
		if !channel {
			return nil, invalid
		}
		log, e := api.ChannelsGetAdminLog(ctx, &tg.ChannelsGetAdminLogRequest{Channel: ch.InputChannel(), Limit: 100})
		if e != nil {
			return nil, e
		}
		out := []object{}
		for _, event := range log.Events {
			out = append(out, object{"id": strconv.FormatInt(event.ID, 10), "user_id": event.UserID, "date": event.Date, "action": event.Action.TypeName()})
		}
		return out, nil
	case "get_invite_link", "export_chat_invite":
		if r.name == "get_invite_link" {
			if name, ok := r.peer.Username(); ok && name != "" {
				return "https://t.me/" + name, nil
			}
			var current tg.ExportedChatInviteClass
			if channel {
				v, e := ch.FullRaw(ctx)
				if e != nil {
					return nil, e
				}
				current = v.ExportedInvite
			} else {
				v, e := basic.FullRaw(ctx)
				if e != nil {
					return nil, e
				}
				current = v.ExportedInvite
			}
			if link, ok := current.(*tg.ChatInviteExported); ok && !link.Revoked {
				return link.Link, nil
			}
		}
		v, e := api.MessagesExportChatInvite(ctx, &tg.MessagesExportChatInviteRequest{Peer: r.dst})
		if e != nil {
			return nil, e
		}
		if link, ok := v.(*tg.ChatInviteExported); ok {
			return link.Link, nil
		}
	}
	return nil, invalid
}

func adminFields(v *tg.ChatAdminRights) map[string]*bool {
	return map[string]*bool{
		"change_info":     &v.ChangeInfo,
		"post_messages":   &v.PostMessages,
		"edit_messages":   &v.EditMessages,
		"delete_messages": &v.DeleteMessages,
		"ban_users":       &v.BanUsers,
		"invite_users":    &v.InviteUsers,
		"pin_messages":    &v.PinMessages,
		"add_admins":      &v.AddAdmins,
		"anonymous":       &v.Anonymous,
		"manage_call":     &v.ManageCall,
		"manage_topics":   &v.ManageTopics,
		"other":           &v.Other,
	}
}

func (r *request) changeMember() (any, error) {
	u, e := r.user(r.UserID)
	if e != nil {
		return nil, e
	}
	if u.Raw().Self || u.ID() == r.userID {
		return nil, denied
	}
	ctx, api := r.ctx, r.api
	if basic, ok := r.peer.(peers.Chat); ok {
		switch r.name {
		case "remove_user":
			return updates(api.MessagesDeleteChatUser(ctx, &tg.MessagesDeleteChatUserRequest{ChatID: basic.ID(), UserID: u.InputUser()}))
		case "promote_admin", "demote_admin":
			if len(r.Rights) > 0 {
				return nil, invalid
			}
			return confirmed(api.MessagesEditChatAdmin(ctx, &tg.MessagesEditChatAdminRequest{ChatID: basic.ID(), UserID: u.InputUser(), IsAdmin: r.name == "promote_admin"}))
		}
		return nil, invalid
	}
	ch := r.peer.(peers.Channel).InputChannel()
	get := func() (tg.ChannelParticipantClass, error) {
		v, e := api.ChannelsGetParticipant(ctx, &tg.ChannelsGetParticipantRequest{Channel: ch, Participant: u.InputPeer()})
		if e != nil {
			return nil, e
		}
		return v.Participant, nil
	}
	switch r.name {
	case "ban_user", "unban_user", "remove_user":
		ban := func(restrict bool) (tg.UpdatesClass, error) {
			return api.ChannelsEditBanned(ctx, &tg.ChannelsEditBannedRequest{Channel: ch, Participant: u.InputPeer(), BannedRights: tg.ChatBannedRights{ViewMessages: restrict}})
		}
		if r.name != "remove_user" {
			return updates(ban(r.name == "ban_user"))
		}
		v, e := get()
		if e != nil {
			return nil, e
		}
		switch member := v.(type) {
		case *tg.ChannelParticipant:
		case *tg.ChannelParticipantBanned:
			if member.Left || member.BannedRights.ViewMessages {
				return nil, denied
			}
		default:
			return nil, denied
		}
		if _, e = ban(true); e != nil {
			return nil, e
		}
		if _, e = ban(false); e != nil {
			return nil, actionError("Member was removed but may still be banned. Check membership and use unban_user.")
		}
		return nil, nil
	}
	var rights tg.ChatAdminRights
	rank := str(r.Rank)
	switch r.name {
	case "promote_admin":
		for k, field := range adminFields(&rights) {
			*field = k != "add_admins" && k != "anonymous"
		}
		fields := adminFields(&rights)
		for k, b := range r.Rights {
			if fields[k] == nil {
				return nil, invalid
			}
			*fields[k] = b
		}
	case "edit_admin_rights":
		if r.Mode == "patch" {
			member, e := get()
			if e != nil {
				return nil, e
			}
			existing, ok := member.(*tg.ChannelParticipantAdmin)
			if !ok {
				return nil, denied
			}
			rights = existing.AdminRights
			rights.Flags = 0
			if r.Rank == nil {
				rank = existing.Rank
			}
		} else if r.Mode != "" && r.Mode != "replace" {
			return nil, invalid
		}
		fields := adminFields(&rights)
		inputs := map[string]*bool{
			"change_info":     r.ChangeInfo,
			"post_messages":   r.PostMessages,
			"edit_messages":   r.EditMessages,
			"delete_messages": r.DeleteMessages,
			"ban_users":       r.BanUsers,
			"invite_users":    r.InviteUsers,
			"pin_messages":    r.PinMessages,
			"add_admins":      r.AddAdmins,
			"anonymous":       r.Anonymous,
			"manage_call":     r.ManageCall,
			"manage_topics":   r.ManageTopics,
			"other":           r.Other,
		}
		changed := r.Rank != nil && r.Mode == "patch"
		for k, b := range inputs {
			if b != nil {
				*fields[k] = *b
				changed = true
			}
		}
		if !changed || units(rank) > 16 {
			return nil, invalid
		}
	}
	return updates(api.ChannelsEditAdmin(ctx, &tg.ChannelsEditAdminRequest{Channel: ch, UserID: u.InputUser(), AdminRights: rights, Rank: rank}))
}

func (r *request) members() (any, error) {
	var target int64
	var targetPeer tg.InputPeerClass
	if r.name == "get_member_admin_status" {
		u, e := r.user(r.UserID)
		if e != nil {
			return nil, e
		}
		target = u.ID()
		targetPeer = u.InputPeer()
	}
	size := def(r.PageSize, 200)
	offset := (def(r.Page, 1) - 1) * size
	out := []object{}
	add := func(v any, users map[int64]*tg.User) {
		var id int64
		switch m := v.(type) {
		case interface{ GetUserID() int64 }:
			id = m.GetUserID()
		case *tg.ChannelParticipantBanned:
			id = int64(peerID(m.Peer))
		default:
			return
		}
		if target != 0 && target != id {
			return
		}
		if r.policy.block.matches(constant.TDLibPeerID(id), "", 0, true) {
			return
		}
		o := object{"id": id, "role": "member"}
		if u := users[id]; u != nil {
			if r.policy.block.matches(constant.TDLibPeerID(id), u.Username, 0, true) {
				return
			}
			o["name"] = cleanName(u.FirstName + " " + u.LastName)
			o["username"] = u.Username
		}
		switch v.(type) {
		case *tg.ChannelParticipantAdmin, *tg.ChatParticipantAdmin:
			o["role"] = "admin"
		case *tg.ChatParticipantCreator, *tg.ChannelParticipantCreator:
			o["role"] = "creator"
		case *tg.ChannelParticipantBanned:
			o["role"] = "banned"
		}
		if r.name == "get_admins" && o["role"] == "member" {
			return
		}
		if admin, ok := v.(interface{ GetAdminRights() tg.ChatAdminRights }); ok {
			a := admin.GetAdminRights()
			fields := adminFields(&a)
			fields["post_stories"] = &a.PostStories
			fields["edit_stories"] = &a.EditStories
			fields["delete_stories"] = &a.DeleteStories
			fields["manage_direct_messages"] = &a.ManageDirectMessages
			fields["manage_ranks"] = &a.ManageRanks
			fields["manage_linked_peers"] = &a.ManageLinkedPeers
			fields["manage_welcome_messages"] = &a.ManageWelcomeMessages
			o["admin_rights"] = fields
		}
		if ranked, ok := v.(interface{ GetRank() (string, bool) }); ok {
			rank, _ := ranked.GetRank()
			o["rank"] = cleanText(rank)
		}
		out = append(out, o)
	}
	if ch, ok := r.peer.(peers.Channel); ok {
		if target != 0 {
			res, e := r.api.ChannelsGetParticipant(r.ctx, &tg.ChannelsGetParticipantRequest{Channel: ch.InputChannel(), Participant: targetPeer})
			if e != nil {
				return nil, e
			}
			add(res.Participant, res.MapUsers().UserToMap())
		} else {
			var filter tg.ChannelParticipantsFilterClass = &tg.ChannelParticipantsRecent{}
			if r.name == "get_admins" {
				filter = &tg.ChannelParticipantsAdmins{}
			}
			if r.name == "get_banned_users" {
				filter = &tg.ChannelParticipantsKicked{}
			}
			for {
				res, e := r.api.ChannelsGetParticipants(r.ctx, &tg.ChannelsGetParticipantsRequest{Channel: ch.InputChannel(), Filter: filter, Offset: offset, Limit: size})
				if e != nil {
					return nil, e
				}
				results, ok := res.AsModified()
				if !ok || len(results.Participants) == 0 {
					break
				}
				if e = r.peers.Apply(r.ctx, results.Users, results.Chats); e != nil {
					return nil, e
				}
				users := results.MapUsers().UserToMap()
				for _, member := range results.Participants {
					add(member, users)
				}
				offset += len(results.Participants)
				if r.name == "get_participants" || offset >= results.Count {
					break
				}
			}
		}
	} else {
		if r.name == "get_banned_users" {
			return nil, invalid
		}
		res, e := r.api.MessagesGetFullChat(r.ctx, r.peer.ID())
		if e != nil {
			return nil, e
		}
		full, ok := res.FullChat.(*tg.ChatFull)
		if !ok {
			return nil, invalid
		}
		parts, ok := full.Participants.(*tg.ChatParticipants)
		if !ok {
			return nil, denied
		}
		users := res.MapUsers().UserToMap()
		for _, m := range parts.Participants {
			add(m, users)
		}
		if r.name == "get_participants" {
			out = out[min(offset, len(out)):min(offset+size, len(out))]
		}
	}
	if target != 0 {
		if len(out) != 1 {
			return nil, invalid
		}
		return out[0], nil
	}
	return out, nil
}
