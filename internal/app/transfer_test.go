package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"

	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duongbui234/telegram-mcp-go/internal/files"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTransferHTTP(t *testing.T) {
	t.Parallel()
	data := []byte("\x00\x00\x00\x18ftypisom" + strings.Repeat("a", 64))
	var sends atomic.Int32
	a := testAccount(t, func(ctx context.Context, in bin.Encoder, out bin.Decoder) error {
		switch v := out.(type) {
		case *tg.UsersUserFull:
			v.FullUser.ID = 42
		case *tg.MessagesMessagesBox:
			id := in.(*tg.MessagesGetMessagesRequest).ID[0].(*tg.InputMessageID).ID
			m := message(id, 42)
			m.Out = id == 23
			m.Message = ""
			m.Media = &tg.MessageMediaDocument{Video: !m.Out, Document: &tg.Document{ID: 100, MimeType: "video/mp4", Size: int64(len(data)), Attributes: []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: "test.mp4"}}}}
			v.Messages = &tg.MessagesMessages{Messages: []tg.MessageClass{m}}
		case *tg.UploadFileBox:
			v.File = &tg.UploadFile{Bytes: data}
		case *tg.BoolBox:
			if _, ok := in.(*tg.UploadSaveFilePartRequest); !ok {
				return invalid
			}
			v.Bool = &tg.BoolTrue{}
		case *tg.UpdatesBox:
			req := in.(*tg.MessagesSendMediaRequest)
			if req.Peer.(*tg.InputPeerUser).UserID != 42 || !req.Media.(*tg.InputMediaUploadedDocument).ForceFile || req.Message != "" {
				return invalid
			}
			sends.Add(1)
			v.Updates = &tg.UpdateShortSentMessage{ID: 23}
		default:
			return fmt.Errorf("%T", in)
		}
		return nil
	})
	active, _ := exposed("none+prepare_upload,prepare_media_stream,send_local_document", registry)
	s := server([]*account{a}, active, 4*time.Second)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true})
	ts := httptest.NewServer(a.transfers.routes(handler))
	defer ts.Close()
	a.cfg.MediaBaseURL = ts.URL
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	cs, e := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cs.Close()
	call := func(name string, args object, valid bool) object {
		t.Helper()
		res, e := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		if e != nil {
			t.Fatal(e)
		}
		text := res.Content[0].(*mcp.TextContent).Text
		if res.IsError == valid {
			t.Fatal(name, "unexpected result", res.IsError)
		}
		var result object
		if valid && json.Unmarshal([]byte(text), &result) != nil {
			t.Fatal(name, "invalid result")
		}
		return result
	}
	call("prepare_upload", object{"filename": "../escape"}, false)
	slot := call("prepare_upload", object{"filename": "report.txt"}, true)
	for _, code := range []int{201, 403} {
		req, _ := http.NewRequest("PUT", slot["url"].(string), strings.NewReader("test contents"))
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != code {
			t.Fatal(resp.StatusCode)
		}
	}
	if b, e := os.ReadFile(slot["file_path"].(string)); e != nil || string(b) != "test contents" {
		t.Fatal(e)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "grant.json")
	if err := files.CreatePrivate(path, ""); err != nil {
		t.Fatal(err)
	}
	a.cfg.StreamGrant = path
	write := func(g grant) {
		b, e := json.Marshal(g)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	g := grant{Account: "demo", ChatID: 42, Messages: []int{7}, Expires: float64(time.Now().Unix() - 1)}
	write(g)
	args := object{"account": "demo", "chat_id": 42, "message_id": 7}
	call("prepare_media_stream", args, false)
	g.Expires += 180
	write(g)
	ticket := call("prepare_media_stream", args, true)
	for _, code := range []int{200, 403} {
		req, _ := http.NewRequest("POST", ts.URL+"/media/stream", nil)
		req.Header.Set("Authorization", "Bearer "+ticket["token"].(string))
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != code || e != nil || code == 200 && string(b) != string(data) {
			t.Fatal(resp.StatusCode, e)
		}
	}
	g.Action = "send_document"
	g.Path = filepath.Join(dir, "test.mp4")
	g.Size = int64(len(data))
	g.SHA = fmt.Sprintf("%x", sha256.Sum256(data))
	g.Messages = nil
	if e = os.WriteFile(g.Path, data, 0600); e != nil {
		t.Fatal(e)
	}
	write(g)
	args = object{"account": "demo", "chat_id": 42, "sha256": strings.Repeat("0", 64)}
	call("send_local_document", args, false)
	args["sha256"] = g.SHA
	call("send_local_document", args, true)
	call("send_local_document", args, false)
	if sends.Load() != 1 {
		t.Fatal("delivery count", sends.Load())
	}
}
func TestRemoteCannotClaimLocal(t *testing.T) {
	t.Parallel()
	var tickets transfers
	h := tickets.routes(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(localHeader) != "" {
			t.Error("spoofed header")
		}
	}))
	for _, ip := range []string{"192.0.2.1:80", "127.0.0.1:80"} {
		req := httptest.NewRequest("POST", "http://localhost/mcp", nil)
		req.RemoteAddr = ip
		req.Header.Set(localHeader, "1")
		if ip == "127.0.0.1:80" {
			req.Header.Set("X-Forwarded-For", "192.0.2.1")
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}
func TestPDF(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"gs", "pdftotext", "pdftoppm"} {
		if _, e := exec.LookPath(name); e != nil {
			t.Skip(name)
		}
	}
	r := request{ctx: t.Context()}
	for _, program := range []string{"/Helvetica findfont 12 scalefont setfont 20 40 moveto (Sample) show", "10 10 25 25 rectfill"} {
		cmd := exec.Command("gs", "-q", "-dSAFER", "-dBATCH", "-dNOPAUSE", "-sDEVICE=pdfwrite", "-sOutputFile=-", "-")
		cmd.Stdin = strings.NewReader("%!PS\n" + program + " showpage\n")
		b, e := cmd.Output()
		if e != nil {
			t.Fatal(e)
		}
		v, e := r.document(b, attachment{MIME: "application/pdf"})
		if e != nil {
			t.Fatal(e)
		}
		if strings.Contains(program, "Sample") && !strings.Contains(fmt.Sprint(v), "Sample") {
			t.Error(v)
		}
	}
	if len(r.images) != 1 {
		t.Fatal("expected scan")
	}
}
