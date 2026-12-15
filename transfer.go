package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

const blockSize = 512 << 10
const maxTransfer = 4 << 30
const localHeader = "X-Telegram-Mcp-Local"

type ticket struct {
	expires time.Time
	method  string
	serve   http.HandlerFunc
}
type transfers struct {
	mu      sync.Mutex
	tickets map[string]ticket
}

func (t *transfers) issue(ttl time.Duration, method string, serve http.HandlerFunc) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tickets == nil {
		t.tickets = map[string]ticket{}
	}
	now := time.Now()
	for k, v := range t.tickets {
		if !now.Before(v.expires) {
			delete(t.tickets, k)
		}
	}
	if len(t.tickets) >= 128 {
		return "", denied
	}
	key := rand.Text()
	t.tickets[key] = ticket{now.Add(ttl), method, serve}
	return key, nil
}
func localRequest(r *http.Request) bool {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil || !net.ParseIP(host).IsLoopback() || !allowed(r.Host, "", false) {
		return false
	}
	for k := range r.Header {
		key := strings.ToLower(k)
		if key == "origin" || key == "forwarded" || key == "x-real-ip" || strings.HasPrefix(key, "x-forwarded-") {
			return false
		}
	}
	return true
}
func (t *transfers) handle(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("token")
	if r.Method == http.MethodPost {
		if !localRequest(r) {
			w.WriteHeader(403)
			return
		}
		var ok bool
		key, ok = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			w.WriteHeader(403)
			return
		}
	}
	t.mu.Lock()
	slot, ok := t.tickets[key]
	if ok && slot.method == r.Method {
		delete(t.tickets, key)
	} else {
		ok = false
	}
	t.mu.Unlock()
	if !ok || time.Now().After(slot.expires) {
		w.WriteHeader(403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	slot.serve(w, r)
}
func (t *transfers) routes(mcpHandler http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /media/upload/{token}", t.handle)
	mux.HandleFunc("POST /media/stream", t.handle)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Del(localHeader)
		if localRequest(r) {
			r.Header.Set(localHeader, "1")
		}
		mcpHandler.ServeHTTP(w, r)
	}))
	return mux
}
func (r *request) prepareUpload() (any, error) {
	base := strings.TrimRight(os.Getenv("TELEGRAM_MEDIA_BASE_URL"), "/")
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && !(u.Scheme == "http" && allowed(u.Host, "", false)) {
		return nil, actionError("Configure TELEGRAM_MEDIA_BASE_URL with HTTPS or a loopback HTTP URL.")
	}
	roots := r.files.effective(r.ctx, r.session)
	name := strings.TrimSpace(r.Filename)
	if len(roots) == 0 || name == "" || name == "." || filepath.Base(name) != name || badPath(name) || strings.ContainsAny(name, "/\\:\r\n") {
		return nil, invalid
	}
	dir := filepath.Join("uploads", rand.Text())
	path := filepath.Join(roots[0], dir, name)
	policy := r.files
	key, e := r.transfers.issue(time.Hour, http.MethodPut, func(w http.ResponseWriter, req *http.Request) {
		if req.ContentLength > maxFile {
			w.WriteHeader(413)
			return
		}
		root, e := os.OpenRoot(roots[0])
		if e != nil {
			w.WriteHeader(403)
			return
		}
		defer root.Close()
		if e = root.MkdirAll(dir, 0700); e != nil {
			w.WriteHeader(403)
			return
		}
		_, e = policy.write(roots, "prepare_upload", path, false, func(dst io.Writer) error {
			n, e := io.Copy(dst, http.MaxBytesReader(w, req.Body, maxFile))
			if e == nil && n == 0 {
				return invalid
			}
			return e
		})
		if e != nil {
			root.Remove(dir)
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	if e != nil {
		return nil, e
	}
	return object{"url": base + "/media/upload/" + key, "file_path": path, "expires_in": 3600}, nil
}

type grant struct {
	Account  string  `json:"account"`
	ChatID   int64   `json:"chat_id"`
	Messages []int   `json:"message_ids"`
	Expires  float64 `json:"expires"`
	Action   string  `json:"action"`
	Path     string  `json:"path"`
	Size     int64   `json:"size"`
	SHA      string  `json:"sha256"`
	info     os.FileInfo
	file     string
}

func (a *account) grant(chat int64, message int, digest string) (grant, error) {
	var g grant
	path := os.Getenv("TELEGRAM_LOCAL_STREAM_GRANT")
	if !filepath.IsAbs(path) {
		return g, denied
	}
	actual, e := filepath.EvalSymlinks(path)
	if e != nil || actual != path {
		return g, denied
	}
	for _, root := range a.files.roots {
		if within(root, path) {
			return g, denied
		}
	}
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
		return g, denied
	}
	f, e := os.Open(path)
	if e != nil {
		return g, denied
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !os.SameFile(st, current) || !privateOwner(f, current) {
		return g, denied
	}
	data, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || json.Unmarshal(data, &g) != nil || g.Account != a.label || chat <= 0 || g.ChatID != chat {
		return g, denied
	}
	remaining := g.Expires - float64(time.Now().UnixMilli())/1000
	if remaining <= 0 || remaining > 3600 {
		return g, denied
	}
	if message > 0 {
		if g.Action == "send_document" || !slices.Contains(g.Messages, message) {
			return g, denied
		}
	} else {
		hash, e := hex.DecodeString(digest)
		if e != nil || len(hash) != 32 || remaining > 1800 || g.Action != "send_document" || g.SHA != digest || g.Size <= 0 || g.Size > maxTransfer || !filepath.IsAbs(g.Path) || !strings.EqualFold(filepath.Ext(g.Path), ".mp4") {
			return g, denied
		}
	}
	g.info = st
	g.file = path
	return g, nil
}

func (r *request) transfer() (any, error) {
	if r.transfers == nil {
		return nil, actionError("This transfer requires Streamable HTTP.")
	}
	if r.name == "prepare_upload" {
		return r.prepareUpload()
	}
	user, ok := r.peer.(peers.User)
	if !ok || user.Raw().Deleted || user.Raw().Bot || user.Raw().Self || user.ID() == r.userID || strconv.FormatInt(user.ID(), 10) != string(r.ChatID) {
		return nil, denied
	}
	g, e := r.grant(user.ID(), r.MessageID, r.SHA256)
	if e != nil {
		return nil, e
	}
	if r.name == "send_local_document" {
		return r.sendGranted(g)
	}
	full, e := r.api.UsersGetFullUser(r.ctx, user.InputUser())
	if e != nil {
		return nil, e
	}
	if full.FullUser.ID != user.ID() || full.FullUser.NoforwardsMyEnabled || full.FullUser.NoforwardsPeerEnabled {
		return nil, denied
	}
	msg, e := r.one(r.MessageID)
	if e != nil {
		return nil, e
	}
	media, ok := msg.Media.(*tg.MessageMediaDocument)
	if !ok || msg.Out || msg.Noforwards || media.TTLSeconds != 0 || msg.FromID != nil && peerID(msg.FromID) != user.TDLibPeerID() {
		return nil, denied
	}
	info, e := mediaInfo(media)
	if e != nil || info.Size > maxTransfer || (!media.Voice && info.MIME != "video/mp4" && info.MIME != "video/quicktime") || r.Offset < 0 || r.Offset >= info.Size || r.Offset%blockSize != 0 {
		return nil, denied
	}
	account, offset, mid := r.account, r.Offset, r.MessageID
	key, e := r.transfers.issue(time.Minute, http.MethodPost, func(w http.ResponseWriter, req *http.Request) {
		grant, e := account.grant(user.ID(), mid, "")
		if e != nil || !os.SameFile(grant.info, g.info) {
			w.WriteHeader(403)
			return
		}
		remaining := info.Size - offset
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(remaining, 10))
		bounded := &cappedWriter{w, remaining}
		_, e = account.client.Download(info.location).WithOffset(offset).WithSize(info.Size).Stream(req.Context(), bounded)
		if e != nil || bounded.left != 0 {
			panic(http.ErrAbortHandler)
		}
	})
	if e != nil {
		return nil, e
	}
	return object{"token": key, "block": blockSize, "size": info.Size, "name": info.Name, "voice": media.Voice, "fingerprint": fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d", info.ID, info.Size))))}, nil
}

func (r *request) sendGranted(g grant) (any, error) {
	actual, e := filepath.EvalSymlinks(g.Path)
	if e != nil || actual != g.Path {
		return nil, denied
	}
	exts := r.files.extensions["send_file"]
	if len(exts) > 0 && !slices.Contains(exts, ".mp4") {
		return nil, denied
	}
	in, e := os.Lstat(g.Path)
	if e != nil || !in.Mode().IsRegular() || in.Size() != g.Size {
		return nil, denied
	}
	f, e := os.Open(g.Path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !os.SameFile(in, st) {
		return nil, denied
	}
	var header [12]byte
	if _, e = f.ReadAt(header[:], 0); e != nil || string(header[4:8]) != "ftyp" {
		return nil, denied
	}
	me, e := r.self(r.ctx)
	if e != nil {
		return nil, e
	}
	parts := 4000
	if me.Premium {
		parts = 8000
	}
	if g.Size > int64(parts)*blockSize {
		return nil, invalid
	}
	ctx, cancel := context.WithDeadline(r.ctx, time.UnixMilli(int64(g.Expires*1000)))
	defer cancel()
	hash := sha256.New()
	if n, e := io.Copy(hash, io.LimitReader(f, g.Size+1)); e != nil || n != g.Size || hex.EncodeToString(hash.Sum(nil)) != g.SHA {
		return nil, denied
	}
	if _, e = f.Seek(0, io.SeekStart); e != nil {
		return nil, e
	}
	// Consume the exact grant before uploading. Only one caller can remove it.
	current, e := r.grant(g.ChatID, 0, g.SHA)
	if e != nil || !os.SameFile(g.info, current.info) || g.Path != current.Path || current.Size != g.Size || current.Expires != g.Expires || os.Remove(g.file) != nil {
		return nil, denied
	}
	hash.Reset()
	name := filepath.Base(g.Path)
	file, e := r.client.Uploader().Upload(ctx, uploader.NewUpload(name, io.TeeReader(io.LimitReader(f, g.Size), hash), g.Size))
	if e != nil {
		return nil, e
	}
	if hex.EncodeToString(hash.Sum(nil)) != g.SHA || ctx.Err() != nil {
		return nil, denied
	}
	doc := &tg.InputMediaUploadedDocument{File: file, MimeType: "video/mp4", ForceFile: true, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: name}}}
	uncertain := actionError("Delivery uncertain. Check the destination and do not retry.")
	sent, e := r.api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{Peer: r.dst, Media: doc, RandomID: randomID()})
	if e != nil {
		return nil, uncertain
	}
	id := 0
	if v, ok := sent.(*tg.UpdateShortSentMessage); ok {
		id = v.ID
	}
	for _, item := range unpack(sent) {
		if v, ok := item.(*tg.UpdateNewMessage); ok {
			id = v.Message.GetID()
		}
	}
	if id <= 0 {
		return nil, uncertain
	}
	verified, e := r.one(id)
	if e != nil || !verified.Out || verified.Message != "" {
		return nil, uncertain
	}
	media, ok := verified.Media.(*tg.MessageMediaDocument)
	if !ok || media.Video {
		return nil, uncertain
	}
	info, e := mediaInfo(media)
	if e != nil || info.Name != name || info.Size != g.Size {
		return nil, uncertain
	}
	return object{"message_id": id, "name": name, "size": g.Size, "sha256": g.SHA}, nil
}
