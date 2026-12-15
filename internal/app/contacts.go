package app

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/duongbui234/telegram-mcp-go/internal/gate"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

type contactInput struct {
	Phone     string `json:"phone"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name,omitempty"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

var international = regexp.MustCompile("^\\+[1-9][0-9]{6,14}$")

func phone(s string) (string, error) {
	s = strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "").Replace(s)
	if !international.MatchString(s) {
		return "", invalid
	}
	return s[1:], nil
}

func namedUser(id scalar) scalar {
	if _, ok := gate.Marked(string(id)); ok || id == "me" || id == "self" || strings.HasPrefix(string(id), "@") {
		return id
	}
	return "@" + id
}

func (r *request) user(id scalar) (peers.User, error) {
	p, e := r.gate.Peer(r.ctx, string(id))
	if e != nil {
		return peers.User{}, e
	}
	u, ok := p.(peers.User)
	if !ok {
		return peers.User{}, invalid
	}
	return u, nil
}

func (r *request) users(ids []scalar) ([]tg.InputUserClass, error) {
	list := []tg.InputUserClass{}
	seen := map[int64]bool{}
	for _, id := range ids {
		u, e := r.user(id)
		if e != nil {
			return nil, e
		}
		if seen[u.ID()] {
			return nil, invalid
		}
		seen[u.ID()] = true
		list = append(list, u.InputUser())
	}
	return list, nil
}

func (r *request) contactList() (any, error) {
	var users []tg.UserClass
	switch r.name {
	case "get_blocked_users":
		v, e := r.api.ContactsGetBlocked(r.ctx, &tg.ContactsGetBlockedRequest{Limit: 100})
		if e != nil {
			return nil, e
		}
		users = v.GetUsers()
	case "search_contacts":
		v, e := r.api.ContactsSearch(r.ctx, &tg.ContactsSearchRequest{Q: r.Query, Limit: 50})
		if e != nil {
			return nil, e
		}
		users = v.Users
	default:
		v, e := r.api.ContactsGetContacts(r.ctx, 0)
		if e != nil {
			return nil, e
		}
		if c, ok := v.AsModified(); ok {
			users = c.Users
		}
	}
	if e := r.peers.Apply(r.ctx, users, nil); e != nil {
		return nil, e
	}
	out := []any{}
	for _, item := range users {
		u, ok := item.(*tg.User)
		if !ok {
			continue
		}
		p := r.peers.User(u)
		if !r.gate.Visible(p, 0) {
			continue
		}
		if r.name == "get_contact_ids" {
			out = append(out, u.ID)
			continue
		}
		entry := describe(p)
		if u.Phone != "" {
			entry["phone"] = u.Phone
		}
		if r.name == "get_direct_chat_by_contact" {
			q := strings.ToLower(strings.TrimSpace(r.ContactQuery))
			if q == "" {
				return nil, invalid
			}
			if !strings.Contains(strings.ToLower(p.VisibleName()+" @"+u.Username+" "+u.Phone), q) {
				continue
			}
			d, e := r.dialog(p)
			if e == invalid {
				continue
			}
			if e != nil {
				return nil, e
			}
			entry["chat_id"] = u.ID
			entry["unread"] = d.UnreadCount
		}
		out = append(out, entry)
	}
	if r.name == "search_contacts" {
		matches := aliasMap{}
		if e := r.aliases(r.ctx, false, func(m aliasMap) error {
			for k, id := range m {
				if strings.Contains(k, aliasKey(r.Query)) {
					matches[k] = id
				}
			}
			return nil
		}); e != nil {
			return nil, e
		}
		for k, id := range matches {
			if p, e := r.gate.Peer(r.ctx, strconv.FormatInt(int64(id), 10)); e == nil {
				o := describe(p)
				o["alias"] = k
				out = append(out, o)
			}
		}
	}
	return out, nil
}

func (r *request) contacts() (any, error) {
	api, ctx := r.api, r.ctx
	switch r.name {
	case "list_contacts", "get_direct_chat_by_contact", "search_contacts", "get_contact_ids", "export_contacts", "get_blocked_users":
		return r.contactList()
	case "set_contact_alias", "list_contact_aliases", "delete_contact_alias":
		return r.aliasTool()
	case "resolve_phone":
		p, e := r.byPhone(r.Phone)
		if e != nil {
			return nil, e
		}
		return describe(p), nil
	case "get_contact_chats":
		u, ok := r.peer.(peers.User)
		if !ok {
			return nil, invalid
		}
		common, e := api.MessagesGetCommonChats(ctx, &tg.MessagesGetCommonChatsRequest{UserID: u.InputUser(), Limit: 100})
		if e != nil {
			return nil, e
		}
		groups, e := r.chatResults(nil, common.GetChats())
		if e != nil {
			return nil, e
		}
		result := object{"common_chats": groups}
		if d, e := r.dialog(u); e == nil {
			result["direct_chat_id"] = peerID(d.Peer)
		} else if e != invalid {
			return nil, e
		}
		return result, nil
	case "get_last_interaction":
		if _, ok := r.peer.(peers.User); !ok {
			return nil, invalid
		}
		r.Limit = 1
		return r.history()
	case "add_contact", "import_contacts":
		list := r.ImportList
		if r.name == "add_contact" {
			if r.Username != "" {
				u, e := r.user(namedUser(r.Username))
				if e != nil {
					return nil, e
				}
				digits := ""
				if r.Phone != "" {
					digits, e = phone(r.Phone)
					if e != nil {
						return nil, e
					}
				}
				return updates(api.ContactsAddContact(ctx, &tg.ContactsAddContactRequest{ID: u.InputUser(), FirstName: def(str(r.FirstName), u.Raw().FirstName), LastName: def(str(r.LastName), u.Raw().LastName), Phone: digits}))
			}
			list = []contactInput{{r.Phone, str(r.FirstName), str(r.LastName)}}
		}
		if len(list) == 0 || len(list) > 500 {
			return nil, invalid
		}
		if r.gate.Allowlisted() {
			return nil, denied
		}
		contacts := make([]tg.InputPhoneContact, len(list))
		for i, c := range list {
			digits, e := phone(c.Phone)
			if e != nil || strings.TrimSpace(c.FirstName) == "" {
				return nil, invalid
			}
			contacts[i] = tg.InputPhoneContact{ClientID: int64(i + 1), Phone: "+" + digits, FirstName: c.FirstName, LastName: c.LastName}
		}
		res, e := api.ContactsImportContacts(ctx, contacts)
		if e != nil {
			return nil, e
		}
		return object{"imported": len(res.Imported), "retry_contact_ids": res.RetryContacts}, nil
	case "send_contact":
		digits, e := phone(r.PhoneNumber)
		if e != nil || strings.TrimSpace(str(r.FirstName)) == "" {
			return nil, invalid
		}
		reply, e := r.reply(0)
		if e != nil {
			return nil, e
		}
		return updates(api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
			Peer:     r.dst,
			RandomID: randomID(),
			Silent:   r.Silent,
			ReplyTo:  reply,
			Media: &tg.InputMediaContact{PhoneNumber: "+" + digits,
				FirstName: str(r.FirstName),
				LastName:  str(r.LastName),
				Vcard:     r.Vcard},
		}))
	}
	u, ok := r.peer.(peers.User)
	if !ok || u.Raw().Self {
		return nil, invalid
	}
	switch r.name {
	case "delete_contact":
		return updates(api.ContactsDeleteContacts(ctx, []tg.InputUserClass{u.InputUser()}))
	case "block_user":
		return confirmed(api.ContactsBlock(ctx, &tg.ContactsBlockRequest{ID: r.dst}))
	case "unblock_user":
		return confirmed(api.ContactsUnblock(ctx, &tg.ContactsUnblockRequest{ID: r.dst}))
	}
	return nil, invalid
}

func (r *request) byPhone(number string) (peers.Peer, error) {
	digits, e := phone(number)
	if e != nil {
		return nil, e
	}
	if e = r.reservePhone(); e != nil {
		return nil, e
	}
	found, e := r.api.ContactsResolvePhone(r.ctx, digits)
	if e != nil {
		return nil, e
	}
	if e = r.peers.Apply(r.ctx, found.Users, found.Chats); e != nil {
		return nil, e
	}
	p, e := r.peers.ResolvePeer(r.ctx, found.Peer)
	if e != nil {
		return nil, e
	}
	if !r.gate.Visible(p, 0) {
		return nil, denied
	}
	return p, nil
}
