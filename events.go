package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

type checkpoint struct {
	ChatID  scalar `json:"chat_id"`
	AfterID int    `json:"after_id"`
}
type event struct {
	Seq       int64                `json:"seq"`
	Chat      constant.TDLibPeerID `json:"chat_id"`
	Type      string               `json:"chat_type"`
	Message   int                  `json:"message_id"`
	Sender    constant.TDLibPeerID `json:"sender_id,omitempty"`
	Out       bool                 `json:"out"`
	Addressed bool                 `json:"addressed"`
	Topic     int                  `json:"topic,omitempty"`
	Reply     int                  `json:"reply_to,omitempty"`
	Service   bool                 `json:"service"`
	Date      string               `json:"date"`
	Account   string               `json:"account"`
	when      time.Time
}
type burst struct {
	first, last event
	count       int
	timer       *time.Timer
}

func (b *burst) summary() object {
	return object{"event": true, "account": b.last.Account, "chat_id": b.last.Chat, "first_message_id": b.first.Message, "last_message_id": b.last.Message, "message_count": b.count, "burst_seconds": b.last.when.Sub(b.first.when).Seconds()}
}

type eventLog struct {
	mu       sync.Mutex
	boot     string
	seq      int64
	rows     []event
	capacity int
	wake     chan struct{}
	pending  map[constant.TDLibPeerID]*burst
	feed     string
	settle   time.Duration
	enabled  bool
	failed   bool
}

func newEvents(roots ...string) (*eventLog, error) {
	n, e := strconv.Atoi(env("TELEGRAM_EVENT_LOG_SIZE", "2000"))
	if e != nil || n < 0 || n > 100000 {
		return nil, invalid
	}
	base, e := os.UserConfigDir()
	if e != nil {
		return nil, e
	}
	path := env("TELEGRAM_EVENT_FEED_FILE", filepath.Join(base, "telegram-mcp-go", "incoming_feed.jsonl"))
	parent, e := filepath.EvalSymlinks(filepath.Dir(path))
	if e != nil || !filepath.IsAbs(path) {
		return nil, invalid
	}
	path = filepath.Join(parent, filepath.Base(path))
	for _, root := range roots {
		if within(root, path) {
			return nil, denied
		}
	}
	auto, e := boolean("TELEGRAM_EVENT_FEED")
	if e != nil {
		return nil, e
	}
	return &eventLog{boot: rand.Text(), capacity: n, wake: make(chan struct{}), pending: map[constant.TDLibPeerID]*burst{}, feed: path, enabled: auto, settle: 6 * time.Second}, nil
}
func (l *eventLog) appendFeed(row object) error {
	if !filepath.IsAbs(l.feed) {
		return denied
	}
	if st, e := os.Lstat(l.feed); e == nil && !st.Mode().IsRegular() {
		return denied
	}
	f, e := os.OpenFile(l.feed, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = f.Chmod(0600); e != nil {
		return e
	}
	if row != nil {
		return json.NewEncoder(f).Encode(row)
	}
	return nil
}
func (l *eventLog) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.enabled = false
	for _, b := range l.pending {
		if b.timer != nil {
			b.timer.Stop()
			b.timer = nil
		}
	}
}
func (l *eventLog) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.boot, l.seq, l.rows = rand.Text(), 0, nil
	close(l.wake)
	l.wake = make(chan struct{})
}
func (l *eventLog) add(v event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	v.Seq = l.seq
	v.when = time.Now()
	// A bounded log of metadata only. The caller fetches message bodies separately.
	cap := max(1, l.capacity)
	if len(l.rows) < cap {
		l.rows = append(l.rows, v)
	} else {
		l.rows[(v.Seq-1)%int64(cap)] = v
	}
	close(l.wake)
	l.wake = make(chan struct{})
	if v.Out {
		return
	}
	b := &burst{first: v, last: v, count: 1}
	if prev := l.pending[v.Chat]; prev != nil {
		if prev.timer != nil {
			prev.timer.Stop()
		}
		b.first = prev.first
		b.count += prev.count
	}
	if l.pending[v.Chat] == nil && len(l.pending) >= cap {
		oldest := v
		for _, p := range l.pending {
			if p.last.when.Before(oldest.when) {
				oldest = p.last
			}
		}
		if prev := l.pending[oldest.Chat]; prev != nil {
			if prev.timer != nil {
				prev.timer.Stop()
			}
			delete(l.pending, oldest.Chat)
		}
	}
	l.pending[v.Chat] = b
	if !l.enabled {
		return
	}
	b.timer = time.AfterFunc(l.settle, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if !l.enabled || l.pending[v.Chat] != b {
			return
		}
		delete(l.pending, v.Chat)
		if l.appendFeed(b.summary()) != nil {
			l.failed = true
			l.enabled = false
		}
	})
}

func chatKind(p peers.Peer) string {
	switch v := p.(type) {
	case peers.User:
		return "private"
	case peers.Chat:
		return "group"
	case peers.Channel:
		if v.Raw().Megagroup {
			return "supergroup"
		}
	}
	return "channel"
}
func (a *account) recordUpdates(ctx context.Context, updates tg.UpdatesClass) {
	if v, ok := updates.(interface {
		GetUsers() []tg.UserClass
		GetChats() []tg.ChatClass
	}); ok {
		if a.peers.Apply(ctx, v.GetUsers(), v.GetChats()) != nil {
			return
		}
	}
	var messages []tg.MessageClass
	switch u := updates.(type) {
	case *tg.UpdateShortMessage:
		from := u.UserID
		if u.Out {
			from = a.userID
		}
		m := &tg.Message{ID: u.ID, Date: u.Date, PeerID: &tg.PeerUser{UserID: u.UserID}, FromID: &tg.PeerUser{UserID: from}, Out: u.Out, Mentioned: u.Mentioned, ReplyTo: u.ReplyTo}
		m.SetFlags()
		messages = append(messages, m)
	case *tg.UpdateShortChatMessage:
		m := &tg.Message{ID: u.ID, Date: u.Date, PeerID: &tg.PeerChat{ChatID: u.ChatID}, FromID: &tg.PeerUser{UserID: u.FromID}, Out: u.Out, Mentioned: u.Mentioned, ReplyTo: u.ReplyTo}
		m.SetFlags()
		messages = append(messages, m)
	default:
		for _, item := range unpack(updates) {
			switch v := item.(type) {
			case *tg.UpdateNewMessage:
				messages = append(messages, v.Message)
			case *tg.UpdateNewChannelMessage:
				messages = append(messages, v.Message)
			}
		}
	}
	for _, msg := range messages {
		m, ok := msg.AsNotEmpty()
		if !ok {
			continue
		}
		p, e := a.peers.ResolvePeer(ctx, m.GetPeerID())
		if e != nil {
			continue
		}
		kind := chatKind(p)
		if kind == "channel" {
			continue
		}
		topic := 0
		if c, ok := p.(peers.Channel); ok && c.Raw().Forum {
			topic = topicOf(m)
		}
		name, _ := p.Username()
		if _, e = a.policy.check(p.TDLibPeerID(), name, topic, false, false); e != nil {
			continue
		}
		from, _ := m.GetFromID()
		_, service := m.(*tg.MessageService)
		v := event{Chat: p.TDLibPeerID(), Type: kind, Sender: peerID(from), Message: m.GetID(), Account: a.label, Out: m.GetOut(), Addressed: !m.GetOut() && (kind == "private" || m.GetMentioned()), Topic: topic, Service: service, Date: time.Unix(int64(m.GetDate()), 0).UTC().Format(time.RFC3339)}
		if h, _ := m.GetReplyTo(); h != nil {
			if header, ok := h.(*tg.MessageReplyHeader); ok {
				v.Reply = header.ReplyToMsgID
			}
		}
		a.events.add(v)
	}
}

func (r *request) after(p peers.Peer, after *int, limit int) (object, error) {
	req := &tg.MessagesGetHistoryRequest{Peer: p.InputPeer(), Limit: limit}
	next := 0
	if after != nil {
		if *after < 0 || *after >= math.MaxInt32 {
			return nil, invalid
		}
		next = *after
		req.MinID = next
		req.OffsetID = next + 1
		req.AddOffset = -limit
	}
	msgs, e := r.result(r.api.MessagesGetHistory(r.ctx, req))
	if e != nil {
		return nil, e
	}
	slices.SortFunc(msgs, func(a, b tg.NotEmptyMessage) int { return a.GetID() - b.GetID() })
	records := []object{}
	for _, m := range msgs {
		if peerID(m.GetPeerID()) != p.TDLibPeerID() {
			return nil, invalid
		}
		if m.GetID() <= next {
			continue
		}
		next = m.GetID()
		if !r.visible(p, topicOf(m)) {
			continue
		}
		o := messageInfo(m)
		o["out"] = m.GetOut()
		o["mentioned"] = m.GetMentioned()
		o["addressed"] = !m.GetOut() && (chatKind(p) == "private" || m.GetMentioned())
		records = append(records, o)
	}
	return object{"chat_id": p.TDLibPeerID(), "chat_type": chatKind(p), "next_after_id": next, "has_more": len(msgs) >= limit, "messages": records}, nil
}
func (r *request) batch() (any, error) {
	if len(r.Checkpoints) == 0 || len(r.Checkpoints) > 20 || r.LimitPerChat < 0 {
		return nil, invalid
	}
	seen := map[scalar]bool{}
	for _, cp := range r.Checkpoints {
		if cp.ChatID == "" || cp.AfterID < 0 || cp.AfterID >= math.MaxInt32 || seen[cp.ChatID] {
			return nil, invalid
		}
		seen[cp.ChatID] = true
	}
	stopped := false
	rows := []object{}
	for _, cp := range r.Checkpoints {
		row := object{"chat_id": cp.ChatID, "next_after_id": cp.AfterID, "messages": []object{}}
		if stopped {
			row["status"] = "deferred"
		} else {
			p, e := r.scopedForum(r.ctx, string(cp.ChatID))
			if e == nil {
				var data object
				data, e = r.after(p, &cp.AfterID, min(100, def(r.LimitPerChat, 50)))
				if e == nil {
					row = data
					row["status"] = "ok"
				}
			}
			if e != nil {
				row["error"] = safeError(r.name, e)
				row["status"] = "error"
				_, stopped = tgerr.AsFloodWait(e)
			}
		}
		rows = append(rows, row)
	}
	return object{"results": rows}, nil
}

func (r *request) eventTool() (any, error) {
	switch r.name {
	case "get_messages_after":
		return r.after(r.peer, r.AfterID, def(r.Limit, 50))
	case "get_messages_after_batch":
		return r.batch()
	}
	l := r.events
	if l == nil || r.SettleMS < 0 || r.SettleMS > 300000 || r.MaxWaitMS < 0 || r.MaxWaitMS > 100000 {
		return nil, invalid
	}
	settle := time.Duration(def(r.SettleMS, 6000)) * time.Millisecond
	switch r.name {
	case "enable_incoming_feed", "disable_incoming_feed", "incoming_feed_status":
		if r.name == "disable_incoming_feed" {
			l.stop()
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if r.name == "enable_incoming_feed" {
			if e := l.appendFeed(nil); e != nil {
				return nil, e
			}
			l.enabled = true
			l.failed = false
			l.settle = settle
		}
		return object{"enabled": l.enabled, "feed_file": l.feed, "settle_ms": l.settle.Milliseconds(), "write_failed": l.failed}, nil
	}
	wait := time.Duration(def(r.MaxWaitMS, 50000)) * time.Millisecond
	if r.Timeout != nil {
		if *r.Timeout < 0 {
			return nil, invalid
		}
		wait = time.Duration(min(*r.Timeout, 100) * float64(time.Second))
	}
	end := time.Now().Add(wait)
	if d, ok := r.ctx.Deadline(); ok && end.After(d.Add(-100*time.Millisecond)) {
		end = d.Add(-100 * time.Millisecond)
	}
	var target constant.TDLibPeerID
	if r.peer != nil {
		target = r.peer.TDLibPeerID()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	log := r.name == "wait_for_events"
	after := r.AfterSeq
	boot := l.boot
	limit := def(r.Limit, 100)
	for {
		remaining := time.Until(end)
		if log {
			out := object{"boot": l.boot, "last_seq": l.seq, "events": []event{}, "gap": false}
			if l.capacity == 0 || after < 0 {
				return out, nil
			}
			if boot != l.boot || r.Boot != "" && r.Boot != l.boot || after > l.seq {
				out["gap"], out["reset"] = true, true
				return out, nil
			}
			first := l.seq - int64(len(l.rows)) + 1
			gap := after+1 < first
			picked := []event{}
			for i := max(first, after+1); i <= l.seq; i++ {
				v := l.rows[(i-1)%int64(len(l.rows))]
				if target != 0 && target != v.Chat {
					continue
				}
				picked = append(picked, v)
				if len(picked) == limit {
					out["last_seq"] = v.Seq
					break
				}
			}
			if gap || len(picked) > 0 || remaining <= 0 {
				out["events"], out["gap"] = picked, gap
				return out, nil
			}
			after = l.seq
		} else {
			var chats []object
			for chat, b := range l.pending {
				if target != 0 && chat != target {
					continue
				}
				if r.name == "wait_for_new_message" {
					chats = append(chats, object{"chat_id": chat, "count": b.count, "last_message_id": b.last.Message})
					continue
				}
				quiet := settle - time.Since(b.last.when)
				if quiet <= 0 {
					if b.timer != nil {
						b.timer.Stop()
					}
					delete(l.pending, chat)
					return b.summary(), nil
				}
				remaining = min(quiet, remaining)
			}
			if len(chats) > 0 {
				return object{"event": true, "pending_chats": chats}, nil
			}
		}
		if remaining <= 0 {
			return object{"event": false}, nil
		}
		wake := l.wake
		l.mu.Unlock()
		select {
		case <-r.ctx.Done():
			l.mu.Lock()
			return nil, r.ctx.Err()
		case <-wake:
		case <-time.After(remaining):
		}
		l.mu.Lock()
	}
}
