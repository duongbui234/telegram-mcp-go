package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/tg"
)

func (r *request) folderLimits() (object, error) {
	me, e := r.self(r.ctx)
	if e != nil {
		return nil, e
	}
	tier := "default"
	if me.Premium {
		tier = "premium"
	}
	values := map[string]int{}
	cfg, e := r.api.HelpGetAppConfig(r.ctx, 0)
	if e == nil {
		if result, ok := cfg.AsModified(); ok {
			if obj, ok := result.Config.(*tg.JSONObject); ok {
				for _, p := range obj.Value {
					if v, ok := p.Value.(*tg.JSONNumber); ok && v.Value > 0 {
						values[p.Key] = int(v.Value)
					}
				}
			}
		}
	}
	limits := object{}
	for name, base := range map[string]string{"folders": "dialog_filters_limit", "chats_per_folder": "dialog_filters_chats_limit", "pinned_per_folder": "dialogs_folder_pinned_limit"} {
		limits[name] = nil
		if n := values[base+"_"+tier]; n > 0 {
			limits[name] = n
		}
	}
	return object{"premium": me.Premium, "config_available": len(values) > 0, "limits": limits, "title_limit_utf16": 12}, nil
}

func folderID(f tg.DialogFilterClass) int {
	if v, ok := f.(interface{ GetID() int }); ok {
		return v.GetID()
	}
	return 0
}

func findFolder(list *tg.MessagesDialogFilters, id int) tg.DialogFilterClass {
	for _, f := range list.Filters {
		if folderID(f) == id {
			return f
		}
	}
	return nil
}

func (r *request) inputID(p tg.InputPeerClass) (id constant.TDLibPeerID, err error) {
	switch v := p.(type) {
	case *tg.InputPeerChat:
		id.Chat(v.ChatID)
	case *tg.InputPeerUser:
		id.User(v.UserID)
	case *tg.InputPeerChannel:
		id.Channel(v.ChannelID)
	case *tg.InputPeerSelf:
		u, e := r.self(r.ctx)
		if e != nil {
			return 0, e
		}
		id.User(u.ID)
	default:
		return 0, invalid
	}
	return id, nil
}

func folderFlags(f *tg.DialogFilter) map[string]*bool {
	return map[string]*bool{
		"contacts":         &f.Contacts,
		"non_contacts":     &f.NonContacts,
		"groups":           &f.Groups,
		"broadcasts":       &f.Broadcasts,
		"bots":             &f.Bots,
		"exclude_muted":    &f.ExcludeMuted,
		"exclude_read":     &f.ExcludeRead,
		"exclude_archived": &f.ExcludeArchived,
		"title_noanimate":  &f.TitleNoanimate,
	}
}

func folderLists(f *tg.DialogFilter) map[string]*[]tg.InputPeerClass {
	return map[string]*[]tg.InputPeerClass{"include_chat_ids": &f.IncludePeers, "exclude_chat_ids": &f.ExcludePeers, "pinned_chat_ids": &f.PinnedPeers}
}

func (r *request) folderState(filter tg.DialogFilterClass) (object, error) {
	state := object{"id": folderID(filter), "editable": false}
	var f *tg.DialogFilter
	switch v := filter.(type) {
	case *tg.DialogFilterDefault:
		state["type"] = "system"
		return state, nil
	case *tg.DialogFilter:
		state["type"] = "private"
		state["editable"] = true
		f = v
	case *tg.DialogFilterChatlist:
		state["type"] = "shared"
		state["has_my_invites"] = v.HasMyInvites
		f = &tg.DialogFilter{ID: v.ID, Title: v.Title, TitleNoanimate: v.TitleNoanimate, Emoticon: v.Emoticon, Color: v.Color, Flags: v.Flags, IncludePeers: v.IncludePeers, PinnedPeers: v.PinnedPeers}
	default:
		return nil, invalid
	}
	entities := []object{}
	for _, ent := range f.Title.Entities {
		name := ent.TypeName()
		o := object{"_": strings.ToUpper(name[:1]) + name[1:], "offset": ent.GetOffset(), "length": ent.GetLength()}
		if v, ok := ent.(*tg.MessageEntityCustomEmoji); ok {
			o["document_id"] = strconv.FormatInt(v.DocumentID, 10)
		}
		entities = append(entities, o)
	}
	d := object{"title": f.Title.Text, "title_entities": entities, "emoticon": f.Emoticon, "color": nil, "title_noanimate": f.TitleNoanimate}
	if color, ok := f.GetColor(); ok {
		d["color"] = color
	}
	if state["editable"] == true {
		for k, v := range folderFlags(f) {
			d[k] = *v
		}
	}
	for key, peers := range folderLists(f) {
		if state["type"] == "shared" && key == "exclude_chat_ids" {
			continue
		}
		ids := []constant.TDLibPeerID{}
		for _, p := range *peers {
			id, e := r.inputID(p)
			if e != nil {
				return nil, e
			}
			if len(r.policy.allow)+len(r.policy.block) > 0 {
				if _, _, e = r.resolve(r.ctx, strconv.FormatInt(int64(id), 10), 0, false, false); e != nil {
					continue
				}
			}
			ids = append(ids, id)
		}
		if key != "pinned_chat_ids" {
			slices.Sort(ids)
		}
		d[key] = ids
	}
	state["definition"] = d
	b, e := json.Marshal(state)
	if e != nil {
		return nil, e
	}
	state["revision"] = fmt.Sprintf("%x", sha256.Sum256(b))
	return state, nil
}

func (r *request) folderPeers(ids []scalar) ([]tg.InputPeerClass, error) {
	peers := []tg.InputPeerClass{}
	seen := map[constant.TDLibPeerID]bool{}
	for _, id := range ids {
		p, _, e := r.resolve(r.ctx, string(id), 0, false, false)
		if e != nil {
			return nil, e
		}
		if seen[p.TDLibPeerID()] {
			return nil, invalid
		}
		seen[p.TDLibPeerID()] = true
		peers = append(peers, p.InputPeer())
	}
	return peers, nil
}

func patchTitle(title *tg.TextWithEntities, raw json.RawMessage) error {
	var list []struct {
		Kind       string `json:"_"`
		Offset     int    `json:"offset"`
		Length     int    `json:"length"`
		DocumentID scalar `json:"document_id"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&list) != nil || list == nil {
		return invalid
	}
	title.Entities = nil
	for _, v := range list {
		o, n := v.Offset, v.Length
		if o < 0 || n < 1 || o > units(title.Text)-n {
			return invalid
		}
		var ent tg.MessageEntityClass
		switch v.Kind {
		case "MessageEntityCustomEmoji":
			id, e := strconv.ParseInt(string(v.DocumentID), 10, 64)
			if e != nil || id <= 0 {
				return invalid
			}
			ent = &tg.MessageEntityCustomEmoji{Offset: o, Length: n, DocumentID: id}
		case "MessageEntityBold":
			ent = &tg.MessageEntityBold{Offset: o, Length: n}
		case "MessageEntityItalic":
			ent = &tg.MessageEntityItalic{Offset: o, Length: n}
		case "MessageEntityUnderline":
			ent = &tg.MessageEntityUnderline{Offset: o, Length: n}
		case "MessageEntityStrike":
			ent = &tg.MessageEntityStrike{Offset: o, Length: n}
		case "MessageEntitySpoiler":
			ent = &tg.MessageEntitySpoiler{Offset: o, Length: n}
		default:
			return invalid
		}
		title.Entities = append(title.Entities, ent)
	}
	return nil
}

func (r *request) patchFolder(f *tg.DialogFilter) error {
	flags, lists := folderFlags(f), folderLists(f)
	// gotd sets bits for true values on encoding but does not clear old bits.
	color, hasColor := f.GetColor()
	f.Flags = 0
	for key, v := range r.Patch {
		switch key {
		case "title":
			var title string
			if json.Unmarshal(v, &title) != nil || strings.TrimSpace(title) == "" {
				return invalid
			}
			if f.Title.Text != title {
				f.Title = tg.TextWithEntities{Text: title}
			}
		case "title_entities":
			continue
		case "color":
			hasColor = string(v) != "null"
			if hasColor && (json.Unmarshal(v, &color) != nil || color < -1 || color > 6) {
				return invalid
			}
		case "emoticon":
			f.Emoticon = ""
			if json.Unmarshal(v, &f.Emoticon) != nil {
				return invalid
			}
		default:
			if b := flags[key]; b != nil {
				*b = false
				if json.Unmarshal(v, b) != nil {
					return invalid
				}
				continue
			}
			dst := lists[key]
			if dst == nil {
				return invalid
			}
			var ids []int64
			if json.Unmarshal(v, &ids) != nil || ids == nil {
				return invalid
			}
			targets := []scalar{}
			for _, id := range ids {
				if id == 0 {
					return invalid
				}
				targets = append(targets, scalar(strconv.FormatInt(id, 10)))
			}
			peers, e := r.folderPeers(targets)
			if e != nil {
				return e
			}
			*dst = peers
		}
	}
	f.Color = 0
	if hasColor {
		f.SetColor(color)
	}
	if v, ok := r.Patch["title_entities"]; ok {
		return patchTitle(&f.Title, v)
	}
	return nil
}

func (r *request) movePeer(f *tg.DialogFilter) error {
	id := r.peer.TDLibPeerID()
	found := false
	for key, list := range folderLists(f) {
		if key == "exclude_chat_ids" && r.name == "remove_chat_from_folder" {
			continue
		}
		var keep []tg.InputPeerClass
		for _, p := range *list {
			pid, e := r.inputID(p)
			if e != nil {
				return e
			}
			if pid == id {
				found = true
			} else {
				keep = append(keep, p)
			}
		}
		*list = keep
	}
	if r.name == "remove_chat_from_folder" {
		if !found {
			return invalid
		}
		return nil
	}
	if r.Pinned {
		f.PinnedPeers = append(f.PinnedPeers, r.dst)
	} else {
		f.IncludePeers = append(f.IncludePeers, r.dst)
	}
	return nil
}

func (r *request) validFolder(f *tg.DialogFilter, list *tg.MessagesDialogFilters) error {
	if strings.TrimSpace(f.Title.Text) == "" || units(f.Title.Text) > 12 {
		return invalid
	}
	if len(f.IncludePeers)+len(f.PinnedPeers) == 0 && !f.Contacts && !f.NonContacts && !f.Groups && !f.Broadcasts && !f.Bots {
		return invalid
	}
	included := map[constant.TDLibPeerID]bool{}
	for _, list := range [][]tg.InputPeerClass{f.IncludePeers, f.PinnedPeers} {
		for _, p := range list {
			id, e := r.inputID(p)
			if e != nil {
				return e
			}
			included[id] = true
		}
	}
	for _, p := range f.ExcludePeers {
		id, e := r.inputID(p)
		if e != nil {
			return e
		}
		if included[id] {
			return invalid
		}
	}
	if r.name == "remove_chat_from_folder" {
		return nil
	}
	config, e := r.folderLimits()
	if e != nil {
		return e
	}
	limits := config["limits"].(object)
	if n, ok := limits["folders"].(int); ok && r.name == "create_folder" {
		count := 0
		for _, item := range list.Filters {
			if folderID(item) >= 2 {
				count++
			}
		}
		if count >= n {
			return actionError("Folder limit reached.")
		}
	}
	if n, ok := limits["chats_per_folder"].(int); ok && max(len(included), len(f.ExcludePeers)) > n {
		return actionError("Too many explicit chats in this folder.")
	}
	if n, ok := limits["pinned_per_folder"].(int); ok && len(f.PinnedPeers) > n {
		return actionError("Too many pinned chats in this folder.")
	}
	return nil
}

var slugPattern = regexp.MustCompile("^(?:https?://t\\.me/addlist/)?([A-Za-z0-9_-]+)$")

func (r *request) folders() (any, error) {
	if r.name == "get_folder_limits" {
		return r.folderLimits()
	}
	if r.name == "get_chatlist_invite" {
		slug := slugPattern.FindStringSubmatch(r.Link)
		if slug == nil {
			return nil, invalid
		}
		res, e := r.api.ChatlistsCheckChatlistInvite(r.ctx, slug[1])
		if e != nil {
			return nil, e
		}
		entries, e := r.chatResults(res.GetUsers(), res.GetChats())
		if e != nil {
			return nil, e
		}
		switch v := res.(type) {
		case *tg.ChatlistsChatlistInvite:
			return object{"title": cleanName(v.Title.Text), "chats": entries}, nil
		case *tg.ChatlistsChatlistInviteAlready:
			return object{"folder_id": v.FilterID, "chats": entries}, nil
		}
		return nil, invalid
	}
	if (r.name == "get_folder_snapshot" || r.name == "update_folder") && len(r.policy.allow)+len(r.policy.block) > 0 {
		return nil, denied
	}
	if r.FolderID < 0 || r.FolderID > math.MaxInt32 {
		return nil, invalid
	}
	list, e := r.api.MessagesGetDialogFilters(r.ctx)
	if e != nil {
		return nil, e
	}
	switch r.name {
	case "get_folder_snapshot", "list_folders":
		order := []int{}
		states := []object{}
		for _, item := range list.Filters {
			id := folderID(item)
			if r.name == "list_folders" && id < 2 {
				continue
			}
			state, e := r.folderState(item)
			if e != nil {
				return nil, e
			}
			order = append(order, id)
			states = append(states, state)
		}
		return object{"schema_version": 1, "folder_order": order, "folders": states, "tags_enabled": list.TagsEnabled}, nil
	case "reorder_folders":
		expected := []int{}
		for _, item := range list.Filters {
			if id := folderID(item); id >= 2 {
				expected = append(expected, id)
			}
		}
		slices.Sort(expected)
		given := slices.Clone(r.FolderIDs)
		slices.Sort(given)
		if len(given) == 0 || !slices.Equal(expected, given) {
			return nil, invalid
		}
		return confirmed(r.api.MessagesUpdateDialogFiltersOrder(r.ctx, r.FolderIDs))
	}
	var f tg.DialogFilter
	var previous string
	if r.name == "create_folder" {
		id := 2
		for findFolder(list, id) != nil {
			id++
		}
		peers, e := r.folderPeers(r.ChatIDs)
		if e != nil {
			return nil, e
		}
		f = tg.DialogFilter{
			ID:              id,
			Title:           tg.TextWithEntities{Text: r.Title},
			Emoticon:        r.Emoticon,
			IncludePeers:    peers,
			Contacts:        r.Contacts,
			NonContacts:     r.NonContacts,
			Groups:          r.Groups,
			Broadcasts:      r.Broadcasts,
			Bots:            r.Bots,
			ExcludeMuted:    r.ExcludeMuted,
			ExcludeRead:     r.ExcludeRead,
			ExcludeArchived: flagOr(r.ExcludeArchived, true),
		}
	} else {
		item := findFolder(list, r.FolderID)
		if item == nil {
			return nil, invalid
		}
		if r.name == "get_folder" {
			state, e := r.folderState(item)
			if e != nil {
				return nil, e
			}
			var members []tg.InputPeerClass
			switch v := item.(type) {
			case *tg.DialogFilter:
				members = slices.Concat(v.PinnedPeers, v.IncludePeers)
			case *tg.DialogFilterChatlist:
				members = slices.Concat(v.PinnedPeers, v.IncludePeers)
			}
			chats := []object{}
			for _, member := range members {
				if p, e := r.peers.FromInputPeer(r.ctx, member); e == nil && r.visible(p, 0) {
					chats = append(chats, describe(p))
				}
			}
			state["chats"] = chats
			return state, nil
		}
		orig, ok := item.(*tg.DialogFilter)
		if !ok || r.FolderID < 2 {
			return nil, denied
		}
		f = *orig
		switch r.name {
		case "delete_folder":
			return confirmed(r.api.MessagesUpdateDialogFilter(r.ctx, &tg.MessagesUpdateDialogFilterRequest{ID: f.ID}))
		case "update_folder":
			state, e := r.folderState(orig)
			if e != nil {
				return nil, e
			}
			previous = state["revision"].(string)
			if r.ExpectedRevision != "" && previous != r.ExpectedRevision {
				return nil, actionError("Stale folder revision. Read a fresh snapshot.")
			}
			if e = r.patchFolder(&f); e != nil {
				return nil, e
			}
		case "add_chat_to_folder", "remove_chat_from_folder":
			if e = r.movePeer(&f); e != nil {
				return nil, e
			}
		default:
			return nil, invalid
		}
	}
	if e = r.validFolder(&f, list); e != nil {
		return nil, e
	}
	state, e := r.folderState(&f)
	if e != nil {
		return nil, e
	}
	if previous != "" {
		if state["revision"] == previous {
			state["changed"] = false
			return state, nil
		}
		again, e := r.api.MessagesGetDialogFilters(r.ctx)
		if e != nil {
			return nil, e
		}
		current, e := r.folderState(findFolder(again, f.ID))
		if e != nil || current["revision"] != previous {
			return nil, actionError("Folder changed during update. Read a fresh snapshot.")
		}
	}
	if _, e = confirmed(r.api.MessagesUpdateDialogFilter(r.ctx, &tg.MessagesUpdateDialogFilterRequest{ID: f.ID, Filter: &f})); e != nil {
		return nil, e
	}
	state["changed"] = true
	return state, nil
}
