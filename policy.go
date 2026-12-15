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

func (a *account) resolve(ctx context.Context, target string, topic int, write, status bool) (peers.Peer, bool, error) {
	var peer peers.Peer
	var err error
	if id, ok := marked(target); ok {
		peer, err = a.peers.ResolveTDLibID(ctx, id)
	} else if username.MatchString(strings.ToLower(target)) {
		peer, err = a.peers.ResolveDomain(ctx, target[1:])
	} else {
		return nil, false, denied
	}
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
