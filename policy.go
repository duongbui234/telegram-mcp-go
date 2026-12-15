package main

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram/peers"
)

var denied = errors.New("access denied")
var username = regexp.MustCompile("^@[a-z0-9_]+$")

type chatSet map[string]map[int]bool
type policy struct{ allow, block, readStatus chatSet }

func marked(s string) (constant.TDLibPeerID, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	id := constant.TDLibPeerID(n)
	return id, err == nil && strconv.FormatInt(n, 10) == s && (id.IsUser() || id.IsChat() || id.IsChannel())
}

func parseChats(raw string, numeric bool) (chatSet, error) {
	set := chatSet{}
	if raw == "" {
		return set, nil
	}
	for _, v := range strings.Split(raw, ",") {
		key, topic, has := strings.Cut(strings.ToLower(strings.TrimSpace(v)), ":")
		if _, ok := marked(key); !ok && (numeric || !username.MatchString(key)) {
			return nil, denied
		}
		t := 0
		if has {
			n, err := strconv.Atoi(topic)
			if numeric || err != nil || n <= 0 {
				return nil, denied
			}
			t = n
		}
		if set[key] == nil {
			set[key] = map[int]bool{}
		}
		set[key][t] = true
	}
	return set, nil
}

func (s chatSet) matches(id constant.TDLibPeerID, name string, topic int, block bool) bool {
	for _, key := range []string{strconv.FormatInt(int64(id), 10), "@" + strings.ToLower(name)} {
		topics := s[key]
		if topics[0] || topics[topic] || (block && topic == 0 && len(topics) > 0) {
			return true
		}
	}
	return false
}

func (p policy) check(id constant.TDLibPeerID, name string, topic int, write, status bool) (omit bool, err error) {
	if len(p.allow) > 0 && !p.allow.matches(id, name, topic, false) || status && len(p.readStatus) > 0 && !p.readStatus.matches(id, name, topic, false) {
		return false, denied
	}
	if p.block.matches(id, name, topic, true) {
		if !write {
			return false, denied
		}
		return true, nil
	}
	return false, nil
}

func (a *account) lookup(ctx context.Context, target string) (peers.Peer, error) {
	var peer peers.Peer
	var err error
	if target == "me" || target == "self" {
		u, e := a.self(ctx)
		if e != nil {
			return nil, e
		}
		return a.peers.User(u), nil
	}
	if id, ok := marked(target); ok {
		peer, err = a.peers.ResolveTDLibID(ctx, id)
		if err == nil && peer.TDLibPeerID() != id {
			return nil, denied
		}
	} else if username.MatchString(strings.ToLower(target)) {
		peer, err = a.peers.ResolveDomain(ctx, target[1:])
	} else {
		var mapped constant.TDLibPeerID
		if err = a.aliases(ctx, false, func(m aliasMap) error { mapped = m[aliasKey(target)]; return nil }); err != nil {
			return nil, err
		}
		if _, valid := marked(strconv.FormatInt(int64(mapped), 10)); valid {
			return a.lookup(ctx, strconv.FormatInt(int64(mapped), 10))
		}
		return nil, actionError("Unknown contact. Ask the user for an exact marked ID or @username before retrying.")
	}
	return peer, err
}

func (a *account) resolve(ctx context.Context, target string, topic int, write, status bool) (peers.Peer, bool, error) {
	peer, err := a.lookup(ctx, target)
	if err != nil {
		return nil, false, err
	}
	name, _ := peer.Username()
	omit, err := a.policy.check(peer.TDLibPeerID(), name, topic, write, status)
	if err != nil {
		return nil, false, err
	}
	return peer, omit, nil
}

// Only use for reads that check each returned message or topic individually.
func (a *account) scopedForum(ctx context.Context, target string) (peers.Peer, error) {
	peer, err := a.lookup(ctx, target)
	if err != nil {
		return nil, err
	}
	id := peer.TDLibPeerID()
	name, _ := peer.Username()
	if _, e := a.policy.check(id, name, 0, false, false); e == nil {
		return peer, nil
	}
	channel, ok := peer.(peers.Channel)
	if !ok || !channel.Raw().Forum || a.policy.block.matches(id, name, 0, false) {
		return nil, denied
	}
	if len(a.policy.allow) > 0 && !a.policy.allow.matches(id, name, 0, true) {
		return nil, denied
	}
	return peer, nil
}
