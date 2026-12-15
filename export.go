package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

type archive struct {
	Format  string                     `json:"format"`
	Account string                     `json:"account"`
	Chats   map[string]json.RawMessage `json:"chats"`
}

func (r *request) export() (any, error) {
	roots := r.files.effective(r.ctx, r.session)
	ids := r.ChatIDs
	if r.ChatID != "" {
		ids = []scalar{r.ChatID}
	}
	if len(ids) == 0 || !strings.HasSuffix(strings.ToLower(r.OutputPath), ".json") {
		return nil, invalid
	}
	data := archive{Format: r.name + "/1", Account: r.label, Chats: map[string]json.RawMessage{}}
	replace := false
	f, err := r.files.open(roots, r.name, r.OutputPath, false, maxFile)
	if err == nil {
		defer f.Close()
		if !flagOr(r.Resume, true) {
			return nil, denied
		}
		var old archive
		b, e := io.ReadAll(io.LimitReader(f, maxFile+1))
		if e != nil || len(b) > maxFile || json.Unmarshal(b, &old) != nil || old.Format != data.Format || old.Account != data.Account || old.Chats == nil {
			return nil, invalid
		}
		data = old
		replace = true
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	before, err := timestamp(r.OffsetDate)
	if err != nil {
		return nil, err
	}
	count := 0
	var path string
	for _, id := range ids {
		p, _, err := r.resolve(r.ctx, string(id), 0, false, false)
		if err != nil {
			return nil, err
		}
		key := strconv.FormatInt(int64(p.TDLibPeerID()), 10)
		if _, exists := data.Chats[key]; exists {
			continue
		}
		var messages bytes.Buffer
		messages.WriteByte('[')
		n, err := r.exportChat(p, before, &cappedWriter{&messages, maxFile})
		if err != nil {
			return nil, err
		}
		messages.WriteByte(']')
		data.Chats[key] = messages.Bytes()
		path, err = r.files.write(roots, r.name, r.OutputPath, replace, func(w io.Writer) error {
			return json.NewEncoder(&cappedWriter{w, maxFile}).Encode(data)
		})
		if err != nil {
			return nil, err
		}
		count += n
		replace = true
	}
	return object{"path": def(path, r.OutputPath), "messages_written": count, "chats": len(data.Chats)}, nil
}

func (r *request) exportChat(p peers.Peer, before int, w io.Writer) (int, error) {
	minID, offset, count := 0, 0, 0
	unread := r.name == "export_unread_messages"
	if unread {
		d, e := r.dialog(p)
		if e != nil {
			return 0, e
		}
		if d.UnreadCount == 0 {
			return 0, nil
		}
		minID = d.ReadInboxMaxID
	}
	enc := json.NewEncoder(w)
	for r.Limit == 0 || count < r.Limit {
		n := 100
		if r.Limit > 0 {
			n = min(n, r.Limit-count)
		}
		msgs, e := r.result(r.api.MessagesGetHistory(r.ctx, &tg.MessagesGetHistoryRequest{Peer: p.InputPeer(), OffsetID: offset, OffsetDate: before, MinID: minID, Limit: n}))
		if e != nil {
			return count, e
		}
		if len(msgs) == 0 {
			break
		}
		for _, m := range msgs {
			if peerID(m.GetPeerID()) != p.TDLibPeerID() || offset != 0 && m.GetID() >= offset {
				return count, invalid
			}
			offset = m.GetID()
			if r.Limit > 0 && count >= r.Limit {
				return count, nil
			}
			if offset <= minID {
				return count, nil
			}
			if unread && m.GetOut() {
				continue
			}
			o := messageInfo(m)
			if !flagOr(r.IncludeMediaMetadata, true) {
				delete(o, "media_type")
				delete(o, "has_media")
			}
			if count > 0 {
				if _, e = io.WriteString(w, ","); e != nil {
					return count, e
				}
			}
			if e = enc.Encode(o); e != nil {
				return count, e
			}
			count++
		}
	}
	return count, nil
}
