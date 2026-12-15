package app

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/duongbui234/telegram-mcp-go/internal/state"
	"github.com/gotd/td/constant"
)

type aliasMap map[string]constant.TDLibPeerID

func (a *account) stateKey() string { return a.label + "_" + strconv.FormatInt(a.userID, 10) }

func aliasKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func (a *account) aliases(ctx context.Context, write bool, fn func(aliasMap) error) error {
	return state.Update(ctx, a.cfg.AliasesFile, func(all map[string]aliasMap) error {
		if all[a.stateKey()] == nil {
			all[a.stateKey()] = aliasMap{}
		}
		return fn(all[a.stateKey()])
	}, write)
}

func (r *request) aliasTool() (any, error) {
	key := aliasKey(r.Alias)
	list := aliasMap{}
	write := r.name != "list_contact_aliases"
	if write {
		_, numeric := strconv.ParseInt(key, 10, 64)
		if key == "" || key == "me" || key == "self" || len(key) > 256 || strings.HasPrefix(key, "@") || strings.HasPrefix(key, "+") || numeric == nil || strings.IndexFunc(r.Alias, unicode.IsControl) >= 0 {
			return nil, invalid
		}
	}
	err := r.aliases(r.ctx, write, func(m aliasMap) error {
		switch r.name {
		case "set_contact_alias":
			id := r.peer.TDLibPeerID()
			if old, ok := m[key]; ok && old != id && !r.Replace {
				return actionError("Alias already exists. Use replace=true to change it.")
			}
			m[key] = id
		case "delete_contact_alias":
			if _, ok := m[key]; !ok {
				return invalid
			}
			delete(m, key)
		default:
			for k, id := range m {
				list[k] = id
			}
		}
		return nil
	})
	if err != nil || write {
		return nil, err
	}
	for k, id := range list {
		if _, e := r.gate.Peer(r.ctx, strconv.FormatInt(int64(id), 10)); e != nil {
			delete(list, k)
		}
	}
	return list, nil
}

type quota struct {
	Day   string
	Last  int64
	Count int
}

func (r *request) reservePhone() error {
	max, gap := r.cfg.Phone.MaxPerDay, int64(r.cfg.Phone.MinInterval.Seconds())
	if max == 0 && gap == 0 {
		return nil
	}
	return state.Update(r.ctx, r.cfg.PhoneQuotaFile, func(all map[string]quota) error {
		now := time.Now().UTC()
		v := all[r.stateKey()]
		if v.Day != now.Format(time.DateOnly) {
			v.Day = now.Format(time.DateOnly)
			v.Count = 0
		}
		if max > 0 && v.Count >= max {
			return actionError("Phone lookup limit reached. Retry after midnight UTC.")
		}
		if now.Unix()-v.Last < gap {
			return actionError("Phone lookup interval has not elapsed.")
		}
		v.Last = now.Unix()
		v.Count++
		all[r.stateKey()] = v
		return nil
	}, true)
}

// alias returns the marked ID saved under name, or 0.
func (a *account) alias(ctx context.Context, name string) (id constant.TDLibPeerID, err error) {
	err = a.aliases(ctx, false, func(m aliasMap) error { id = m[aliasKey(name)]; return nil })
	return id, err
}

// aliasTarget lets set_contact_alias name the contact by phone number.
func (r *request) aliasTarget() (scalar, error) {
	if !strings.HasPrefix(string(r.ChatID), "+") {
		return r.ChatID, nil
	}
	p, e := r.byPhone(string(r.ChatID))
	if e != nil {
		return "", e
	}
	return scalar(strconv.FormatInt(int64(p.TDLibPeerID()), 10)), nil
}
