package main

import (
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

type command struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

var commandName = regexp.MustCompile("^[a-z0-9_]{1,32}$")

func (r *request) photoUpload() (tg.InputFileClass, error) {
	f, e := r.files.open(r.files.effective(r.ctx, r.session), r.name, r.FilePath, false, 50<<20)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	l, e := r.local(f)
	if e != nil || l.size > 50<<20 || l.mime != "image/jpeg" && l.mime != "image/png" {
		return nil, invalid
	}
	return r.client.Uploader().Upload(r.ctx, uploader.NewUpload(l.name, io.LimitReader(f, l.size), l.size))
}

func (r *request) deletePhoto() (any, error) {
	wanted, e := strconv.ParseInt(def(string(r.PhotoID), "0"), 10, 64)
	if e != nil || wanted < 0 || wanted == 0 && r.PhotoID != "" {
		return nil, invalid
	}
	for offset := 0; ; {
		res, e := r.api.PhotosGetUserPhotos(r.ctx, &tg.PhotosGetUserPhotosRequest{UserID: &tg.InputUserSelf{}, Offset: offset, Limit: 100})
		if e != nil {
			return nil, e
		}
		for i, photo := range res.GetPhotos() {
			if p, ok := photo.(*tg.Photo); ok && (wanted == 0 && i == 0 && offset == 0 || wanted == p.ID) {
				deleted, e := r.api.PhotosDeletePhotos(r.ctx, []tg.InputPhotoClass{p.AsInput()})
				return confirmed(slices.Contains(deleted, p.ID), e)
			}
		}
		offset += len(res.GetPhotos())
		page, more := res.(*tg.PhotosPhotosSlice)
		if wanted == 0 || !more || len(page.Photos) == 0 || offset >= page.Count {
			return nil, invalid
		}
	}
}

func (r *request) profile() (any, error) {
	api, ctx := r.api, r.ctx
	switch r.name {
	case "update_profile":
		if r.FirstName == nil && r.LastName == nil && r.About == nil {
			return nil, invalid
		}
		req := &tg.AccountUpdateProfileRequest{}
		if r.FirstName != nil {
			if strings.TrimSpace(*r.FirstName) == "" {
				return nil, invalid
			}
			req.SetFirstName(*r.FirstName)
		}
		if r.LastName != nil {
			req.SetLastName(*r.LastName)
		}
		if r.About != nil {
			req.SetAbout(*r.About)
		}
		_, e := api.AccountUpdateProfile(ctx, req)
		return nil, e
	case "set_profile_photo":
		file, e := r.photoUpload()
		if e != nil {
			return nil, e
		}
		_, e = api.PhotosUploadProfilePhoto(ctx, &tg.PhotosUploadProfilePhotoRequest{File: file})
		return nil, e
	case "delete_profile_photo":
		return r.deletePhoto()
	case "get_privacy_settings", "set_privacy_settings":
		return r.privacy()
	}
	u, ok := r.peer.(peers.User)
	if !ok {
		return nil, invalid
	}
	switch r.name {
	case "get_user_photos":
		r.Limit = def(r.Limit, 10)
		return r.photos()
	case "get_user_status":
		users, e := api.UsersGetUsers(ctx, []tg.InputUserClass{u.InputUser()})
		if e != nil {
			return nil, e
		}
		if len(users) != 1 {
			return nil, invalid
		}
		current, ok := users[0].(*tg.User)
		if !ok || current.ID != u.ID() || !r.visible(r.peers.User(current), 0) {
			return nil, denied
		}
		status := "unknown"
		if current.Status != nil {
			status = strings.ToLower(strings.TrimPrefix(current.Status.TypeName(), "userStatus"))
		}
		return object{"id": u.ID(), "status": status}, nil
	case "get_full_user", "get_bot_info":
		if r.name == "get_bot_info" && !u.Raw().Bot {
			return nil, invalid
		}
		full, e := u.FullRaw(ctx)
		if e != nil {
			return nil, e
		}
		o := describe(u)
		o["about"] = cleanText(full.About)
		o["common_chats_count"] = full.CommonChatsCount
		if info, ok := full.GetBotInfo(); ok {
			cmds := []command{}
			for _, c := range info.Commands {
				cmds = append(cmds, command{c.Command, cleanText(c.Description)})
			}
			o["commands"] = cmds
			o["description"] = cleanText(info.Description)
		}
		return o, nil
	case "set_bot_commands":
		me, e := r.self(ctx)
		if e != nil {
			return nil, e
		}
		if !me.Bot || me.ID != u.ID() {
			return nil, actionError("Only the authenticated bot can set its own commands.")
		}
		if len(r.Commands) == 0 || len(r.Commands) > 100 {
			return nil, invalid
		}
		req := &tg.BotsSetBotCommandsRequest{Scope: &tg.BotCommandScopeDefault{}}
		for _, c := range r.Commands {
			if !commandName.MatchString(c.Command) || c.Description == "" || units(c.Description) > 256 {
				return nil, invalid
			}
			req.Commands = append(req.Commands, tg.BotCommand{Command: c.Command, Description: c.Description})
		}
		return confirmed(api.BotsSetBotCommands(ctx, req))
	}
	return nil, invalid
}

func (r *request) privacy() (any, error) {
	var key tg.InputPrivacyKeyClass
	switch r.Key {
	case "status":
		key = &tg.InputPrivacyKeyStatusTimestamp{}
	case "":
		if r.name != "get_privacy_settings" {
			return nil, invalid
		}
		key = &tg.InputPrivacyKeyStatusTimestamp{}
	case "phone":
		key = &tg.InputPrivacyKeyPhoneNumber{}
	case "profile_photo":
		key = &tg.InputPrivacyKeyProfilePhoto{}
	default:
		return nil, invalid
	}
	current, e := r.api.AccountGetPrivacy(r.ctx, key)
	if e != nil {
		return nil, e
	}
	if e = r.peers.Apply(r.ctx, current.Users, current.Chats); e != nil {
		return nil, e
	}
	if r.name == "get_privacy_settings" {
		out := []object{}
		for _, rule := range current.Rules {
			item := object{"rule": rule.TypeName()}
			if v, ok := rule.(interface{ GetUsers() []int64 }); ok {
				ids := []int64{}
				for _, id := range v.GetUsers() {
					if _, err := r.user(scalar(strconv.FormatInt(id, 10))); err == nil {
						ids = append(ids, id)
					}
				}
				item["users"] = ids
			}
			out = append(out, item)
		}
		return out, nil
	}
	if len(r.AllowUsers)+len(r.DisallowUsers) == 0 {
		return nil, invalid
	}
	// Preserve all existing exceptions and the base rule. Refuse unknown rules.
	known := map[int64]tg.InputUserClass{}
	for _, v := range current.Users {
		if u, ok := v.(*tg.User); ok && !u.Min {
			known[u.ID] = u.AsInput()
		}
	}
	allowed, blocked := map[int64]tg.InputUserClass{}, map[int64]tg.InputUserClass{}
	var rest []tg.InputPrivacyRuleClass
	for _, rule := range current.Rules {
		var next tg.InputPrivacyRuleClass
		switch v := rule.(type) {
		case *tg.PrivacyValueAllowUsers, *tg.PrivacyValueDisallowUsers:
			dst := allowed
			if _, ok := v.(*tg.PrivacyValueDisallowUsers); ok {
				dst = blocked
			}
			for _, id := range v.(interface{ GetUsers() []int64 }).GetUsers() {
				if known[id] == nil {
					return nil, denied
				}
				dst[id] = known[id]
			}
			continue
		case *tg.PrivacyValueAllowAll:
			next = &tg.InputPrivacyValueAllowAll{}
		case *tg.PrivacyValueDisallowAll:
			next = &tg.InputPrivacyValueDisallowAll{}
		case *tg.PrivacyValueAllowContacts:
			next = &tg.InputPrivacyValueAllowContacts{}
		case *tg.PrivacyValueDisallowContacts:
			next = &tg.InputPrivacyValueDisallowContacts{}
		case *tg.PrivacyValueAllowChatParticipants:
			next = v.AsInput()
		case *tg.PrivacyValueDisallowChatParticipants:
			next = v.AsInput()
		case *tg.PrivacyValueAllowCloseFriends:
			next = &tg.InputPrivacyValueAllowCloseFriends{}
		case *tg.PrivacyValueAllowPremium:
			next = &tg.InputPrivacyValueAllowPremium{}
		case *tg.PrivacyValueAllowBots:
			next = &tg.InputPrivacyValueAllowBots{}
		case *tg.PrivacyValueDisallowBots:
			next = &tg.InputPrivacyValueDisallowBots{}
		default:
			return nil, denied
		}
		rest = append(rest, next)
	}
	for i, ids := range [][]scalar{r.AllowUsers, r.DisallowUsers} {
		dst, other := allowed, blocked
		if i == 1 {
			dst, other = other, dst
		}
		for _, id := range ids {
			u, e := r.user(id)
			if e != nil {
				return nil, e
			}
			if u.Raw().Self || u.ID() == r.userID {
				return nil, invalid
			}
			delete(other, u.ID())
			dst[u.ID()] = u.InputUser()
		}
	}
	rules := []tg.InputPrivacyRuleClass{}
	if len(allowed) > 0 {
		rules = append(rules, &tg.InputPrivacyValueAllowUsers{Users: slices.Collect(maps.Values(allowed))})
	}
	if len(blocked) > 0 {
		rules = append(rules, &tg.InputPrivacyValueDisallowUsers{Users: slices.Collect(maps.Values(blocked))})
	}
	_, e = r.api.AccountSetPrivacy(r.ctx, &tg.AccountSetPrivacyRequest{Key: key, Rules: append(rules, rest...)})
	return nil, e
}
