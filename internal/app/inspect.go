package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

func largestSize(sizes []tg.PhotoSizeClass) (string, int64) {
	kind := ""
	best := 0
	for _, v := range sizes {
		n := 0
		switch s := v.(type) {
		case *tg.PhotoSize:
			n = s.Size
		case *tg.PhotoSizeProgressive:
			if len(s.Sizes) > 0 {
				n = slices.Max(s.Sizes)
			}
		}
		if n > best {
			kind = v.GetType()
			best = n
		}
	}
	return kind, int64(best)
}
func (r *request) fetch(a attachment, limit int64, w io.Writer) error {
	if a.Size <= 0 || a.Size > limit || a.location == nil {
		return denied
	}
	dst := &cappedWriter{w, a.Size}
	_, e := r.client.Download(a.location).WithSize(a.Size).Stream(r.ctx, dst)
	if e == nil && dst.left != 0 {
		return io.ErrUnexpectedEOF
	}
	return e
}
func (r *request) readAttachment(a attachment, limit int64) ([]byte, error) {
	var b bytes.Buffer
	if e := r.fetch(a, limit, &b); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}
func decodeImage(data []byte) (image.Image, error) {
	cfg, _, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 40000000/cfg.Height {
		return nil, invalid
	}
	img, _, e := image.Decode(bytes.NewReader(data))
	return img, e
}
func (r *request) showImage(data []byte) (any, error) {
	img, e := decodeImage(data)
	if e != nil {
		return nil, e
	}
	var jpg bytes.Buffer
	if e = jpeg.Encode(&jpg, img, &jpeg.Options{Quality: 90}); e != nil {
		return nil, e
	}
	r.images = append(r.images, &mcp.ImageContent{Data: jpg.Bytes(), MIMEType: "image/jpeg"})
	return object{"width": img.Bounds().Dx(), "height": img.Bounds().Dy()}, nil
}
func (r *request) savePreview(data []byte) error {
	if r.SavePath == "" {
		return nil
	}
	scope := r.files.Scope(r.ctx, r.session)
	_, e := scope.Write(r.name, r.SavePath, false, func(w io.Writer) error { _, e := w.Write(data); return e })
	return e
}
func (r *request) previewEmoji(d *tg.Document) (any, error) {
	thumb := flagOr(r.Thumbnail, true)
	a := attachment{Size: d.Size, location: d.AsInputDocumentFileLocation("")}
	if thumb {
		if kind, size := largestSize(d.Thumbs); size > 0 {
			a.Size = size
			a.location = d.AsInputDocumentFileLocation(kind)
		}
	}
	data, e := r.readAttachment(a, 20<<20)
	if e != nil {
		return nil, e
	}
	if e = r.savePreview(data); e != nil {
		return nil, e
	}
	if !thumb && (d.MimeType == "application/x-tgsticker" || d.MimeType == "video/webm") {
		if r.SavePath == "" {
			return nil, actionError("Use thumbnail=true or provide save_path for animated emoji.")
		}
		return object{"saved": true, "mime_type": d.MimeType}, nil
	}
	return r.showImage(data)
}

func (r *request) openPhoto() (any, error) {
	if r.PhotoID != "" && r.MessageID != 0 {
		return nil, invalid
	}
	var photo *tg.Photo
	switch {
	case r.MessageID != 0:
		msgs, e := r.exact(r.peer, []int{r.MessageID})
		if e != nil {
			return nil, e
		}
		switch m := msgs[0].(type) {
		case *tg.Message:
			if v, ok := m.Media.(*tg.MessageMediaPhoto); ok && v.TTLSeconds == 0 {
				photo, _ = v.Photo.(*tg.Photo)
			}
		case *tg.MessageService:
			if v, ok := m.Action.(*tg.MessageActionChatEditPhoto); ok {
				photo, _ = v.Photo.(*tg.Photo)
			}
		}
	case r.PhotoID != "":
		items, e := r.photoList(100)
		if e != nil {
			return nil, e
		}
		for _, v := range items {
			if v.PhotoID == string(r.PhotoID) {
				photo = v.photo
				break
			}
		}
	default:
		v, ok, e := r.peer.Photo(r.ctx)
		if e != nil {
			return nil, e
		}
		if ok {
			photo = v
		}
	}
	if photo == nil {
		return nil, invalid
	}
	a, e := mediaInfo(&tg.MessageMediaPhoto{Photo: photo})
	if e != nil {
		return nil, e
	}
	data, e := r.readAttachment(a, 32<<20)
	if e != nil {
		return nil, e
	}
	info, e := r.showImage(data)
	if e != nil {
		return nil, e
	}
	return info, r.savePreview(data)
}
func (r *request) sheet() (any, error) {
	limit := def(r.Limit, 6)
	if limit > 24 || r.Columns < 0 || r.Columns > 8 {
		return nil, invalid
	}
	items, e := r.photoList(limit)
	if e != nil {
		return nil, e
	}
	if len(items) == 0 {
		return items, nil
	}
	cols := min(len(items), def(r.Columns, int(math.Ceil(math.Sqrt(float64(len(items)))))))
	const tile = 320
	canvas := image.NewRGBA(image.Rect(0, 0, cols*tile, ((len(items)+cols-1)/cols)*(tile+22)))
	draw.Draw(canvas, canvas.Bounds(), image.Black, image.Point{}, draw.Src)
	for i, item := range items {
		kind, size := largestSize(item.photo.Sizes)
		for _, v := range item.photo.Sizes {
			if s, ok := v.(*tg.PhotoSize); ok && max(s.W, s.H) >= tile && s.Size > 0 && int64(s.Size) < size {
				kind = s.Type
				size = int64(s.Size)
			}
		}
		data, e := r.readAttachment(attachment{Size: size, location: item.photo.AsInputPhotoFileLocation(kind)}, 16<<20)
		if e != nil {
			return nil, e
		}
		img, e := decodeImage(data)
		if e != nil {
			return nil, e
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		scale := float64(tile-4) / float64(max(w, h))
		w = max(1, int(float64(w)*scale))
		h = max(1, int(float64(h)*scale))
		x, y := i%cols*tile, i/cols*(tile+22)
		ox, oy := x+(tile-w)/2, y+(tile-h)/2
		draw.ApproxBiLinear.Scale(canvas, image.Rect(ox, oy, ox+w, oy+h), img, img.Bounds(), draw.Src, nil)
		label := font.Drawer{Dst: canvas, Src: image.NewUniform(color.White), Face: basicfont.Face7x13, Dot: fixed.P(x+6, y+tile+14)}
		label.DrawString(fmt.Sprintf("%d. %s", i+1, item.PhotoID))
	}
	var b bytes.Buffer
	if e = jpeg.Encode(&b, canvas, &jpeg.Options{Quality: 85}); e != nil {
		return nil, e
	}
	r.images = append(r.images, &mcp.ImageContent{Data: b.Bytes(), MIMEType: "image/jpeg"})
	return items, nil
}

func runMedia(ctx context.Context, stdin []byte, limit int64, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	if errors.Is(cmd.Err, exec.ErrNotFound) {
		return nil, actionError("Missing local executable: " + program)
	}
	hideWindow(cmd)
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "SystemRoot=" + os.Getenv("SystemRoot")}
	var b bytes.Buffer
	cmd.Stdout = &cappedWriter{&b, limit}
	if e := cmd.Run(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}
func (r *request) document(data []byte, a attachment) (any, error) {
	ext := strings.ToLower(filepath.Ext(a.Name))
	if strings.HasPrefix(a.MIME, "image/") || slices.Contains([]string{".jpg", ".jpeg", ".png", ".gif", ".webp"}, ext) {
		return r.showImage(data)
	}
	if a.MIME == "application/pdf" || ext == ".pdf" {
		text, e := runMedia(r.ctx, data, 4<<20, "pdftotext", "-f", "1", "-l", "100", "-enc", "UTF-8", "-", "-")
		if e != nil {
			return nil, e
		}
		if len(bytes.TrimSpace(text)) == 0 {
			first, e := runMedia(r.ctx, data, 12<<20, "pdftoppm", "-singlefile", "-scale-to", "1600", "-jpeg", "-")
			if e != nil {
				return nil, e
			}
			return r.showImage(first)
		}
		data = text
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, actionError("Unsupported document. Supply UTF-8 text, PDF or an image.")
	}
	text := []rune(cleanText(string(data[:min(len(data), 256<<10)])))
	return object{"text": string(text[:min(len(text), 60000)]), "truncated": len(text) > 60000 || len(data) > 256<<10}, nil
}
func (r *request) inspect() (any, error) {
	switch r.name {
	case "open_photo":
		return r.openPhoto()
	case "get_photo_sheet":
		return r.sheet()
	}
	m, e := r.one(r.MessageID)
	if e != nil {
		return nil, e
	}
	info, e := mediaInfo(m.Media)
	if e != nil {
		return nil, e
	}
	if r.name == "view_video" {
		return r.video(info)
	}
	data, e := r.readAttachment(info, 32<<20)
	if e != nil {
		return nil, e
	}
	return r.document(data, info)
}

func secondsArg(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }
