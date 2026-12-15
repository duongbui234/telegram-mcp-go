package main

import (
	"bytes"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
)

const maxFile = 200 << 20

func (r *request) media() (any, error) {
	switch r.name {
	case "get_media_info", "download_media":
		return r.download()
	case "get_sticker_sets":
		res, e := r.api.MessagesGetAllStickers(r.ctx, 0)
		if e != nil {
			return nil, e
		}
		out := []object{}
		if sets, ok := res.AsModified(); ok {
			for _, s := range sets.Sets {
				out = append(out, object{"id": strconv.FormatInt(s.ID, 10), "title": cleanName(s.Title), "short_name": s.ShortName, "count": s.Count})
			}
		}
		return out, nil
	case "list_photos":
		return r.photos()
	case "get_gif_search":
		return r.global()
	case "send_gif":
		return r.sendGIF()
	default:
		return r.sendFiles()
	}
}

func gifDocument(m tg.NotEmptyMessage) *tg.Document {
	if msg, ok := m.(*tg.Message); ok {
		if media, ok := msg.Media.(*tg.MessageMediaDocument); ok {
			doc, _ := media.Document.(*tg.Document)
			return doc
		}
	}
	return nil
}

func (r *request) sendGIF() (any, error) {
	id, e := strconv.ParseInt(string(r.GifID), 10, 64)
	if e != nil || id <= 0 {
		return nil, invalid
	}
	var doc *tg.Document
	if v, ok := r.gifs.Load(id); ok {
		doc = v.(*tg.Document)
	} else {
		res, err := r.api.MessagesGetSavedGifs(r.ctx, 0)
		if err != nil {
			return nil, err
		}
		if list, ok := res.AsModified(); ok {
			for _, v := range list.Gifs {
				if d, ok := v.(*tg.Document); ok && d.ID == id {
					doc = d
					break
				}
			}
		}
	}
	if doc == nil {
		return nil, invalid
	}
	reply, e := r.reply(0)
	if e != nil {
		return nil, e
	}
	return updates(r.api.MessagesSendMedia(r.ctx, &tg.MessagesSendMediaRequest{Peer: r.dst, Media: &tg.InputMediaDocument{ID: doc.AsInput()}, RandomID: randomID(), Silent: r.Silent, ReplyTo: reply}))
}

type photoItem struct {
	PhotoID   string `json:"photo_id"`
	Date      int    `json:"date"`
	MessageID int    `json:"message_id,omitempty"`
	photo     *tg.Photo
}

func (r *request) photos() (any, error) { return r.photoList(def(r.Limit, 20)) }
func (r *request) photoList(limit int) ([]photoItem, error) {
	out := []photoItem{}
	if r.Source != "" && r.Source != "avatars" && r.Source != "messages" {
		return nil, invalid
	}
	if user, ok := r.peer.(peers.User); ok && r.Source != "messages" {
		res, err := r.api.PhotosGetUserPhotos(r.ctx, &tg.PhotosGetUserPhotosRequest{UserID: user.InputUser(), Limit: limit})
		if err != nil {
			return nil, err
		}
		for _, v := range res.GetPhotos() {
			if p, ok := v.(*tg.Photo); ok {
				out = append(out, photoItem{strconv.FormatInt(p.ID, 10), p.Date, 0, p})
			}
		}
		return out, nil
	}
	var filter tg.MessagesFilterClass = &tg.InputMessagesFilterChatPhotos{}
	if r.Source == "messages" {
		filter = &tg.InputMessagesFilterPhotos{}
	}
	msgs, e := r.result(r.api.MessagesSearch(r.ctx, &tg.MessagesSearchRequest{Peer: r.dst, Filter: filter, Limit: limit}))
	if e != nil {
		return nil, e
	}
	for _, m := range msgs {
		if peerID(m.GetPeerID()) != r.peer.TDLibPeerID() {
			continue
		}
		var photo tg.PhotoClass
		switch v := m.(type) {
		case *tg.Message:
			if a, ok := v.Media.(*tg.MessageMediaPhoto); ok {
				photo = a.Photo
			}
		case *tg.MessageService:
			if a, ok := v.Action.(*tg.MessageActionChatEditPhoto); ok {
				photo = a.Photo
			}
		}
		if p, ok := photo.(*tg.Photo); ok {
			out = append(out, photoItem{strconv.FormatInt(p.ID, 10), p.Date, m.GetID(), p})
		}
	}
	return out, nil
}

type attachment struct {
	ID       string `json:"media_id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	MIME     string `json:"mime_type"`
	location tg.InputFileLocationClass
}

func mediaInfo(m tg.MessageMediaClass) (attachment, error) {
	var a attachment
	switch v := m.(type) {
	case *tg.MessageMediaDocument:
		d, ok := v.Document.(*tg.Document)
		if !ok {
			return a, invalid
		}
		a.ID = strconv.FormatInt(d.ID, 10)
		a.Size = d.Size
		a.MIME = d.MimeType
		a.Name = a.ID + ".bin"
		for _, attr := range d.Attributes {
			if f, ok := attr.(*tg.DocumentAttributeFilename); ok {
				a.Name = cleanName(filepath.Base(f.FileName))
			}
		}
		a.location = d.AsInputDocumentFileLocation("")
	case *tg.MessageMediaPhoto:
		p, ok := v.Photo.(*tg.Photo)
		if !ok {
			return a, invalid
		}
		a.ID = strconv.FormatInt(p.ID, 10)
		a.Name = a.ID + ".jpg"
		a.MIME = "image/jpeg"
		kind, size := largestSize(p.Sizes)
		a.Size = size
		a.location = p.AsInputPhotoFileLocation(kind)
	default:
		return a, invalid
	}
	if a.location == nil || a.Size <= 0 {
		return a, invalid
	}
	return a, nil
}

type cappedWriter struct {
	w    io.Writer
	left int64
}

func (w *cappedWriter) Write(b []byte) (int, error) {
	if int64(len(b)) > w.left {
		return 0, denied
	}
	n, e := w.w.Write(b)
	w.left -= int64(n)
	return n, e
}

func (r *request) download() (any, error) {
	m, err := r.one(r.MessageID)
	if err != nil {
		return nil, err
	}
	info, err := mediaInfo(m.Media)
	if err != nil || r.MediaID != "" && string(r.MediaID) != info.ID {
		return nil, invalid
	}
	if r.name == "get_media_info" {
		return info, nil
	}
	roots := r.files.effective(r.ctx, r.session)
	if len(roots) == 0 || info.Size > maxFile {
		return nil, denied
	}
	if r.FilePath == "" {
		root, e := os.OpenRoot(roots[0])
		if e != nil {
			return nil, e
		}
		defer root.Close()
		if e = root.MkdirAll(r.files.download, 0700); e != nil {
			return nil, e
		}
		r.FilePath = filepath.Join(r.files.download, info.ID+filepath.Ext(info.Name))
	}
	path, err := r.files.write(roots, r.name, r.FilePath, false, func(w io.Writer) error {
		return r.fetch(info, maxFile, w)
	})
	if err != nil {
		return nil, err
	}
	out := object{"path": path}
	if r.IncludeMetadata {
		out["media"] = info
	}
	return out, nil
}

type localFile struct {
	file       *os.File
	name, mime string
	size       int64
}

func (r *request) local(f *os.File) (localFile, error) {
	var l localFile
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() <= 0 {
		return l, invalid
	}
	l = localFile{file: f, name: def(r.FileName, st.Name()), size: st.Size()}
	if filepath.Base(l.name) != l.name || badPath(l.name) || l.name == "." || strings.ContainsAny(l.name, "\\\r\n") {
		return l, invalid
	}
	var buf [512]byte
	n, e := f.ReadAt(buf[:], 0)
	if e != nil && e != io.EOF {
		return l, e
	}
	l.mime = http.DetectContentType(buf[:n])
	if l.mime == "application/octet-stream" {
		l.mime = def(mime.TypeByExtension(filepath.Ext(l.name)), l.mime)
	}
	limit := int64(maxFile)
	switch r.name {
	case "send_voice":
		limit = 100 << 20
		if !bytes.HasPrefix(buf[:n], []byte("OggS")) || !bytes.Contains(buf[:n], []byte("OpusHead")) {
			return l, invalid
		}
		l.mime = "audio/ogg"
	case "send_sticker":
		limit = 10 << 20
		if l.mime != "image/webp" {
			return l, invalid
		}
	case "send_album":
		if !strings.HasPrefix(l.mime, "image/") && !strings.HasPrefix(l.mime, "video/") {
			return l, invalid
		}
	}
	if l.size > limit {
		return l, denied
	}
	return l, nil
}

func (r *request) uploaded(f localFile, file tg.InputFileClass) tg.InputMediaClass {
	if !r.ForceDocument && (f.mime == "image/jpeg" || f.mime == "image/png") {
		return &tg.InputMediaUploadedPhoto{File: file}
	}
	doc := &tg.InputMediaUploadedDocument{File: file, MimeType: f.mime, ForceFile: r.ForceDocument, Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: f.name}}}
	switch r.name {
	case "send_voice":
		doc.Attributes = append(doc.Attributes, &tg.DocumentAttributeAudio{Voice: true})
	case "send_sticker":
		doc.Attributes = append(doc.Attributes, &tg.DocumentAttributeSticker{Stickerset: &tg.InputStickerSetEmpty{}})
	}
	return doc
}

func (r *request) sendFiles() (any, error) {
	paths := r.FilePaths
	if r.name != "send_album" && len(paths) == 0 {
		paths = []string{r.FilePath}
	}
	if len(paths) > 10 || r.name == "send_album" && len(paths) < 2 {
		return nil, invalid
	}
	if r.name == "edit_message_media" {
		if _, e := r.one(r.MessageID); e != nil {
			return nil, e
		}
	}
	schedule, err := r.schedule()
	if err != nil {
		return nil, err
	}
	caption, entities, err := r.format(r.Caption)
	if err != nil || units(caption) > 1024 {
		return nil, invalid
	}
	reply, err := r.reply(0)
	if err != nil {
		return nil, err
	}
	roots := r.files.effective(r.ctx, r.session)
	files := []localFile{}
	for _, path := range paths {
		f, e := r.files.open(roots, r.name, path, false, maxFile)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		local, e := r.local(f)
		if e != nil {
			return nil, e
		}
		files = append(files, local)
	}
	album := []tg.InputSingleMedia{}
	for _, f := range files {
		file, e := r.client.Uploader().Upload(r.ctx, uploader.NewUpload(f.name, io.LimitReader(f.file, f.size), f.size))
		if e != nil {
			return nil, e
		}
		if r.name == "upload_file" {
			out := object{"name": f.name, "size": f.size}
			switch v := file.(type) {
			case *tg.InputFile:
				out["id"] = strconv.FormatInt(v.ID, 10)
				out["md5_checksum"] = v.MD5Checksum
			case *tg.InputFileBig:
				out["id"] = strconv.FormatInt(v.ID, 10)
			}
			return out, nil
		}
		media := r.uploaded(f, file)
		if r.name == "edit_message_media" {
			req := &tg.MessagesEditMessageRequest{Peer: r.dst, ID: r.MessageID, Media: media, Entities: entities, Message: caption}
			return updates(r.api.MessagesEditMessage(r.ctx, req))
		}
		if len(files) == 1 {
			return updates(r.api.MessagesSendMedia(r.ctx, &tg.MessagesSendMediaRequest{Peer: r.dst, Media: media, Message: caption, Entities: entities, RandomID: randomID(), ReplyTo: reply, Silent: r.Silent, ScheduleDate: schedule}))
		}
		uploaded, e := r.api.MessagesUploadMedia(r.ctx, &tg.MessagesUploadMediaRequest{Peer: r.dst, Media: media})
		if e != nil {
			return nil, e
		}
		switch v := uploaded.(type) {
		case *tg.MessageMediaPhoto:
			p, ok := v.Photo.(*tg.Photo)
			if !ok {
				return nil, invalid
			}
			media = &tg.InputMediaPhoto{ID: p.AsInput()}
		case *tg.MessageMediaDocument:
			d, ok := v.Document.(*tg.Document)
			if !ok {
				return nil, invalid
			}
			media = &tg.InputMediaDocument{ID: d.AsInput()}
		default:
			return nil, invalid
		}
		album = append(album, tg.InputSingleMedia{Media: media, RandomID: randomID(), Message: caption, Entities: entities})
		caption = ""
		entities = nil
	}
	return updates(r.api.MessagesSendMultiMedia(r.ctx, &tg.MessagesSendMultiMediaRequest{Peer: r.dst, MultiMedia: album, ReplyTo: reply, Silent: r.Silent, ScheduleDate: schedule}))
}
