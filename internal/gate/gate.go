// Package gate is the single seam between tool handlers and Telegram chats.
//
// A Gate turns what the caller typed (marked ID, @username, saved alias, "me")
// into a peer and applies the chat policy: the allowlist, the blocklist, forum
// topic entries and the read-status list. Handlers never look at the policy
// sets themselves; they ask the gate whether a peer may be opened or shown.
package gate

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/duongbui234/telegram-mcp-go/internal/fail"
	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

// Access says how a tool uses the chat it opens. Combine with |.
type Access uint8

const (
	Read   Access = 0
	Write  Access = 1 << iota // a blocklisted chat runs the action but omits the response
	Status                    // read receipts: also requires the read-status list when set
	Forum                     // without a topic, a forum may be opened to filter its topics one by one
)

var username = regexp.MustCompile("^@[a-z0-9_]+$")

// Policy is the parsed chat policy. The zero value allows everything.
type Policy struct{ allow, block, readStatus chatSet }

type chatSet map[string]map[int]bool

// Parse reads the three comma-separated lists. Entries are marked IDs or
// @usernames, optionally with :topic; the read-status list takes marked IDs.
func Parse(allow, block, readStatus string) (Policy, error) {
	var p Policy
	var err error
	if p.allow, err = parseChats(allow, false); err != nil {
		return p, fail.Public("Invalid TELEGRAM_ALLOWED_CHAT_IDS")
	}
	if p.block, err = parseChats(block, false); err != nil {
		return p, fail.Public("Invalid TELEGRAM_BLOCKED_CHAT_IDS")
	}
	if p.readStatus, err = parseChats(readStatus, true); err != nil {
		return p, fail.Public("Invalid TELEGRAM_READ_STATUS_CHAT_IDS")
	}
	return p, nil
}

// Marked parses a TDLib marked peer ID such as -1001234567890.
func Marked(s string) (constant.TDLibPeerID, bool) {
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
		if _, ok := Marked(key); !ok && (numeric || !username.MatchString(key)) {
			return nil, fail.Denied
		}
		t := 0
		if has {
			n, err := strconv.Atoi(topic)
			if numeric || err != nil || n <= 0 {
				return nil, fail.Denied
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

// check applies the policy to one chat (and topic, 0 for the whole chat).
func (p Policy) check(id constant.TDLibPeerID, name string, topic int, access Access) (omit bool, err error) {
	if len(p.allow) > 0 && !p.allow.matches(id, name, topic, false) || access&Status != 0 && len(p.readStatus) > 0 && !p.readStatus.matches(id, name, topic, false) {
		return false, fail.Denied
	}
	if p.block.matches(id, name, topic, true) {
		if access&Write == 0 {
			return false, fail.Denied
		}
		return true, nil
	}
	return false, nil
}

// Gate resolves and admits chats for one Telegram account.
type Gate struct {
	policy  Policy
	peers   *peers.Manager
	self    func(context.Context) (*tg.User, error)
	aliases func(context.Context, string) (constant.TDLibPeerID, error)
}

// New builds a gate. aliases maps a saved alias to a marked ID (0 if unknown).
func New(p Policy, m *peers.Manager, self func(context.Context) (*tg.User, error), aliases func(context.Context, string) (constant.TDLibPeerID, error)) *Gate {
	return &Gate{policy: p, peers: m, self: self, aliases: aliases}
}

// SetPolicy replaces the policy, for tests.
func (g *Gate) SetPolicy(p Policy) { g.policy = p }

// ErrUnknown is returned for a name that is not an ID, @username or alias.
const ErrUnknown = fail.Public("Unknown contact. Ask the user for an exact marked ID or @username before retrying.")

func (g *Gate) lookup(ctx context.Context, target string) (peers.Peer, error) {
	if target == "me" || target == "self" {
		u, err := g.self(ctx)
		if err != nil {
			return nil, err
		}
		return g.peers.User(u), nil
	}
	if id, ok := Marked(target); ok {
		peer, err := g.peers.ResolveTDLibID(ctx, id)
		if err == nil && peer.TDLibPeerID() != id {
			return nil, fail.Denied
		}
		return peer, err
	}
	if username.MatchString(strings.ToLower(target)) {
		return g.peers.ResolveDomain(ctx, target[1:])
	}
	if g.aliases == nil {
		return nil, ErrUnknown
	}
	mapped, err := g.aliases(ctx, target)
	if err != nil {
		return nil, err
	}
	if _, valid := Marked(strconv.FormatInt(int64(mapped), 10)); valid {
		return g.lookup(ctx, strconv.FormatInt(int64(mapped), 10))
	}
	return nil, ErrUnknown
}

// Open resolves target and admits it for access in topic (0 for the whole
// chat). omit is true when a write may run but its response must be hidden.
func (g *Gate) Open(ctx context.Context, target string, topic int, access Access) (peer peers.Peer, omit bool, err error) {
	peer, err = g.lookup(ctx, target)
	if err != nil {
		return nil, false, err
	}
	id, name := key(peer)
	if access&Forum != 0 && topic == 0 {
		return peer, false, g.forum(peer, id, name)
	}
	omit, err = g.policy.check(id, name, topic, access&^Forum)
	if err != nil {
		return nil, false, err
	}
	if topic != 0 {
		if c, ok := peer.(peers.Channel); !ok || !c.Raw().Forum {
			return nil, false, fail.Invalid
		}
	}
	return peer, omit, nil
}

// A forum may be opened when only some of its topics are allowed; the caller
// must then filter each returned message or topic with Visible.
func (g *Gate) forum(peer peers.Peer, id constant.TDLibPeerID, name string) error {
	if _, err := g.policy.check(id, name, 0, Read); err == nil {
		return nil
	}
	channel, ok := peer.(peers.Channel)
	if !ok || !channel.Raw().Forum || g.policy.block.matches(id, name, 0, false) {
		return fail.Denied
	}
	if len(g.policy.allow) > 0 && !g.policy.allow.matches(id, name, 0, true) {
		return fail.Denied
	}
	return nil
}

// Peer opens a secondary chat (a source, a send-as identity, an export) for reading.
func (g *Gate) Peer(ctx context.Context, target string) (peers.Peer, error) {
	p, _, err := g.Open(ctx, target, 0, Read)
	return p, err
}

// Visible reports whether a peer already in hand may be shown in topic.
func (g *Gate) Visible(p peers.Peer, topic int) bool {
	id, name := key(p)
	return g.VisibleID(id, name, topic)
}

// VisibleID is Visible for a chat known only by ID and optional username.
func (g *Gate) VisibleID(id constant.TDLibPeerID, name string, topic int) bool {
	_, err := g.policy.check(id, name, topic, Read)
	return err == nil
}

// Blocked reports whether a user is blocklisted, for filtering member lists
// where the allowlist (a list of chats) does not apply.
func (g *Gate) Blocked(id constant.TDLibPeerID, name string) bool {
	return g.policy.block.matches(id, name, 0, true)
}

// Allowlisted reports whether an allowlist confines the account to listed
// chats. Actions that reach chats not yet known (joining, importing contacts)
// are refused then.
func (g *Gate) Allowlisted() bool { return len(g.policy.allow) > 0 }

// Filtering reports whether any allow or block list is configured.
func (g *Gate) Filtering() bool { return len(g.policy.allow)+len(g.policy.block) > 0 }

func key(p peers.Peer) (constant.TDLibPeerID, string) {
	name, _ := p.Username()
	return p.TDLibPeerID(), name
}
