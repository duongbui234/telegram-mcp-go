package app

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

// This file is the one place that decides how Telegram objects look in tool
// results: peer descriptions, message summaries, names, text and dates.

// stamp renders a Telegram Unix time as RFC 3339 in UTC, the only date format
// tool results use. Zero stays empty.
func stamp(unix int) string {
	if unix == 0 {
		return ""
	}
	return time.Unix(int64(unix), 0).UTC().Format(time.RFC3339)
}

func peerID(p tg.PeerClass) (id constant.TDLibPeerID) {
	switch v := p.(type) {
	case *tg.PeerUser:
		id.User(v.UserID)
	case *tg.PeerChat:
		id.Chat(v.ChatID)
	case *tg.PeerChannel:
		id.Channel(v.ChannelID)
	}
	return
}

func describe(p peers.Peer) object {
	o := object{"id": p.TDLibPeerID(), "name": cleanName(p.VisibleName())}
	if name, ok := p.Username(); ok {
		o["username"] = name
	}
	switch v := p.(type) {
	case peers.User:
		o["type"] = "user"
		o["bot"] = v.Raw().Bot
	case peers.Chat:
		o["type"] = "group"
		o["members"] = v.Raw().ParticipantsCount
	case peers.Channel:
		o["type"] = "channel"
		o["supergroup"] = v.Raw().Megagroup
		o["forum"] = v.Raw().Forum
	}
	return o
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

func topicOf(m tg.NotEmptyMessage) int {
	if v, ok := m.(*tg.MessageService); ok {
		if _, ok := v.Action.(*tg.MessageActionTopicCreate); ok {
			return m.GetID()
		}
	}
	h, _ := m.GetReplyTo()
	if v, ok := h.(*tg.MessageReplyHeader); ok && v.ForumTopic {
		return def(v.ReplyToTopID, v.ReplyToMsgID)
	}
	return 1
}

func cleanText(s string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\n' && c != '\t' || unicode.Is(unicode.Bidi_Control, c) {
			return -1
		}
		return c
	}, s)
}

func messageInfo(m tg.NotEmptyMessage) object {
	out := object{"id": m.GetID(), "chat_id": peerID(m.GetPeerID()), "date": stamp(m.GetDate()), "outgoing": m.GetOut(), "text": ""}
	if from, ok := m.GetFromID(); ok {
		out["from_id"] = peerID(from)
	}
	if h, _ := m.GetReplyTo(); h != nil {
		if v, ok := h.(*tg.MessageReplyHeader); ok {
			out["reply_to"] = v.ReplyToMsgID
			if v.ForumTopic {
				out["topic_id"] = topicOf(m)
			}
		}
	}
	switch v := m.(type) {
	case *tg.Message:
		out["text"] = cleanText(v.Message)
		if v.GroupedID != 0 {
			out["album_id"] = strconv.FormatInt(v.GroupedID, 10)
		}
		if v.Media != nil {
			out["has_media"] = true
			out["media_type"] = v.Media.TypeName()
			if poll, ok := v.Media.(*tg.MessageMediaPoll); ok {
				answers := []string{}
				for _, a := range poll.Poll.Answers {
					if x, ok := a.(*tg.PollAnswer); ok {
						answers = append(answers, cleanText(x.Text.Text))
					}
				}
				out["question"] = cleanText(poll.Poll.Question.Text)
				out["options"] = answers
			}
		}
	case *tg.MessageService:
		if v.Action != nil {
			out["action"] = v.Action.TypeName()
		}
		if call, ok := v.Action.(*tg.MessageActionPhoneCall); ok {
			out["video"] = call.Video
			out["duration"] = call.Duration
			if call.Reason != nil {
				out["end_reason"] = strings.ToLower(strings.TrimPrefix(call.Reason.TypeName(), "phoneCallDiscardReason"))
			}
		}
	}
	return out
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) == 0 {
		return "Unknown"
	}
	return string(r[:min(len(r), 128)])
}
