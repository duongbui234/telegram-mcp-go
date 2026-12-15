package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

func (r *request) poll() (any, error) {
	if len(r.Options) < 2 || len(r.Options) > 10 || strings.TrimSpace(r.Question) == "" || units(r.Question) > 300 {
		return nil, invalid
	}
	closeDate, err := timestamp(r.CloseDate)
	if err != nil || closeDate != 0 && int64(closeDate) <= time.Now().Unix() {
		return nil, invalid
	}
	poll := &tg.InputMediaPoll{Poll: tg.Poll{Question: tg.TextWithEntities{Text: r.Question}, PublicVoters: flagOr(r.PublicVotes, true), MultipleChoice: r.MultipleChoice, Quiz: r.QuizMode, CloseDate: closeDate}}
	for i, opt := range r.Options {
		if strings.TrimSpace(opt.Text) == "" || units(opt.Text) > 100 {
			return nil, invalid
		}
		poll.Poll.Answers = append(poll.Poll.Answers, &tg.PollAnswer{Text: tg.TextWithEntities{Text: opt.Text}, Option: []byte(strconv.Itoa(i))})
		if opt.Correct {
			poll.CorrectAnswers = append(poll.CorrectAnswers, i)
		}
	}
	if r.QuizMode != (len(poll.CorrectAnswers) > 0) || !r.MultipleChoice && len(poll.CorrectAnswers) > 1 {
		return nil, invalid
	}
	reply, e := r.reply(0)
	if e != nil {
		return nil, e
	}
	return updates(r.api.MessagesSendMedia(r.ctx, &tg.MessagesSendMediaRequest{Peer: r.dst, Media: poll, RandomID: randomID(), ReplyTo: reply, Silent: r.Silent}))
}

func (r *request) interact() (any, error) {
	if r.name == "create_poll" {
		return r.poll()
	}
	msg, err := r.one(r.MessageID)
	if err != nil {
		return nil, err
	}
	switch r.name {
	case "vote_poll":
		poll, ok := msg.Media.(*tg.MessageMediaPoll)
		if !ok || poll.Poll.Closed || !poll.Poll.MultipleChoice && len(r.OptionIndices) > 1 {
			return nil, invalid
		}
		options := [][]byte{}
		seen := map[int]bool{}
		for _, i := range r.OptionIndices {
			if i < 0 || i >= len(poll.Poll.Answers) || seen[i] {
				return nil, invalid
			}
			a, ok := poll.Poll.Answers[i].(*tg.PollAnswer)
			if !ok {
				return nil, invalid
			}
			options = append(options, a.Option)
			seen[i] = true
		}
		return updates(r.api.MessagesSendVote(r.ctx, &tg.MessagesSendVoteRequest{Peer: r.dst, MsgID: msg.ID, Options: options}))
	case "send_reaction", "remove_reaction":
		req := &tg.MessagesSendReactionRequest{Peer: r.dst, MsgID: msg.ID, Big: r.Big}
		if r.name == "send_reaction" {
			if r.Emoji == "" {
				return nil, invalid
			}
			req.Reaction = []tg.ReactionClass{&tg.ReactionEmoji{Emoticon: r.Emoji}}
		} else {
			req.SetReaction([]tg.ReactionClass{})
		}
		return updates(r.api.MessagesSendReaction(r.ctx, req))
	case "get_message_reactions":
		result, e := r.api.MessagesGetMessageReactionsList(r.ctx, &tg.MessagesGetMessageReactionsListRequest{Peer: r.dst, ID: msg.ID, Limit: def(r.Limit, 50)})
		if e != nil {
			return nil, e
		}
		out := []object{}
		for _, v := range result.Reactions {
			o := object{"peer_id": peerID(v.PeerID), "date": stamp(v.Date)}
			switch a := v.Reaction.(type) {
			case *tg.ReactionEmoji:
				o["emoji"] = a.Emoticon
			case *tg.ReactionCustomEmoji:
				o["custom_emoji_id"] = strconv.FormatInt(a.DocumentID, 10)
			case *tg.ReactionPaid:
				o["paid"] = true
			}
			out = append(out, o)
		}
		return object{"count": result.Count, "reactions": out}, nil
	}
	return nil, invalid
}

func (r *request) buttons() (any, error) {
	bot, isUser := r.peer.(peers.User)
	if r.name == "prolong_web_view" {
		id, e := strconv.ParseInt(string(r.QueryID), 10, 64)
		if e != nil || !isUser || !bot.Raw().Bot {
			return nil, invalid
		}
		return confirmed(r.api.MessagesProlongWebView(r.ctx, &tg.MessagesProlongWebViewRequest{Peer: r.dst, Bot: bot.InputUser(), QueryID: id}))
	}
	var msgs []tg.NotEmptyMessage
	var err error
	if r.MessageID != 0 {
		msgs, err = r.exact(r.peer, []int{r.MessageID})
	} else {
		msgs, err = r.result(r.api.MessagesGetHistory(r.ctx, &tg.MessagesGetHistoryRequest{Peer: r.dst, Limit: def(r.Limit, 20)}))
	}
	if err != nil {
		return nil, err
	}
	out := []object{}
	for _, m := range msgs {
		v, ok := m.(*tg.Message)
		if !ok || peerID(v.PeerID) != r.peer.TDLibPeerID() {
			continue
		}
		markup, ok := v.ReplyMarkup.(*tg.ReplyInlineMarkup)
		if !ok {
			continue
		}
		var buttons []tg.KeyboardInlineButton
		for _, row := range markup.Rows {
			buttons = append(buttons, row.Buttons...)
		}
		if r.name == "press_inline_button" {
			if (r.ButtonIndex == nil) == (r.ButtonText == "") {
				return nil, invalid
			}
			found := -1
			for i, b := range buttons {
				if r.ButtonIndex != nil && i == *r.ButtonIndex || r.ButtonIndex == nil && b.Text == r.ButtonText {
					if found >= 0 {
						return nil, invalid
					}
					found = i
				}
			}
			if found < 0 {
				return nil, invalid
			}
			req := &tg.MessagesGetBotCallbackAnswerRequest{Peer: r.dst, MsgID: v.ID}
			switch b := buttons[found].Type.(type) {
			case *tg.InlineButtonTypeURL:
				return object{"url": b.URL}, nil
			case *tg.InlineButtonTypeCopy:
				return object{"text": cleanText(b.CopyText)}, nil
			case *tg.InlineButtonTypeCallback:
				if b.RequiresPassword {
					return nil, denied
				}
				req.SetData(b.Data)
			case *tg.InlineButtonTypeGame:
				req.Game = true
			case *tg.InlineButtonTypeWebView:
				if !isUser || !bot.Raw().Bot {
					return nil, invalid
				}
				res, e := r.api.MessagesRequestWebView(r.ctx, &tg.MessagesRequestWebViewRequest{Peer: r.dst, Bot: bot.InputUser(), URL: b.URL, Platform: "web"})
				if e != nil {
					return nil, e
				}
				return object{"web_app_url": res.URL, "web_app_query_id": strconv.FormatInt(res.QueryID, 10)}, nil
			default:
				return nil, denied
			}
			res, e := r.api.MessagesGetBotCallbackAnswer(r.ctx, req)
			if e != nil {
				return nil, e
			}
			return object{"response": cleanText(res.Message), "alert": res.Alert, "url": res.URL}, nil
		}
		for i, b := range buttons {
			out = append(out, object{"message_id": v.ID, "index": i, "text": cleanName(b.Text), "type": b.Type.TypeName()})
		}
	}
	return out, nil
}
