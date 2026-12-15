package main

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestExposure(t *testing.T) {
	tools := append(registry, tool{name: "send"})
	for _, raw := range []string{"none", "none+", "all+get_me", "read-only-send", "all-missing", "none+get_me-list_accounts", "read-only+send-send", "none+get-me", "read-only+send,"} {
		if _, err := exposed(raw, tools); err == nil {
			t.Error(raw)
		}
	}
	for raw, want := range map[string]bool{"read-only": false, "all": true, "none+get_me": false, "read-only+send-list_accounts": true} {
		m, err := exposed(raw, tools)
		if err != nil || !m["get_me"] || m["send"] != want {
			t.Error(raw, m, err)
		}
	}
}

func TestPolicy(t *testing.T) {
	var channel constant.TDLibPeerID
	channel.Channel(42)
	if id, ok := marked("-1000000000042"); !ok || id != channel {
		t.Fatal(id)
	}
	allow, err := parseChats("-1000000000042:9,@News:8,12", false)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := parseChats("@blocked", false)
	status, _ := parseChats("13", true)
	p := policy{allow, block, status}
	for _, id := range []constant.TDLibPeerID{42, -42, channel} {
		if _, err := p.check(id, "", 0, false, false); err == nil {
			t.Fatal(id)
		}
		if _, err := p.check(id, "", 9, false, false); (id == channel) != (err == nil) {
			t.Fatal(id)
		}
	}
	if _, err := p.check(channel, "NEWS", 8, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := p.check(12, "blocked", 0, false, false); err == nil {
		t.Fatal("blocked read")
	}
	if omit, err := p.check(12, "blocked", 0, true, false); !omit || err != nil {
		t.Fatal("blocked write response")
	}
	if _, err := p.check(12, "", 0, false, true); err == nil {
		t.Fatal("read status")
	}
	for _, bad := range []string{"0", "1:0", "@", "42,", "-1000000000000"} {
		if _, err := parseChats(bad, false); err == nil {
			t.Error(bad)
		}
	}
	if _, err := parseChats("@news", true); err == nil {
		t.Fatal("numeric only")
	}
}

func TestRoots(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	p := filePolicy{extensions: map[string][]string{"send": {".txt"}}}
	roots := []string{dir}
	for _, path := range []string{outside, "link.txt", "../a.txt", "*.txt", "foo.exe"} {
		if f, err := p.open(roots, "send", path, false, 100); err == nil {
			f.Close()
			t.Error(path)
		}
	}
	f, err := p.open(roots, "send", "a.txt", true, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("test")
	f.Close()
	if _, err := p.open(roots, "send", "a.txt", true, 0); err == nil {
		t.Fatal("overwrite")
	}
	if _, err := p.open(roots, "send", "a.txt", false, 3); err == nil {
		t.Fatal("size limit")
	}
	if _, err := p.open(nil, "send", "a.txt", false, 0); err == nil {
		t.Fatal("no roots")
	}
	if len(splitRoots("C:/one;D:/two,/three:/four")) != 4 {
		t.Fatal("root separators")
	}
}

func TestPool(t *testing.T) {
	dir := t.TempDir()
	data := make([]byte, 263)
	data[0] = 2
	first := "1" + base64.URLEncoding.EncodeToString(data)
	data[8] = 1
	second := "1" + base64.URLEncoding.EncodeToString(data)
	s := spec{pool: []string{first, first, second}}
	for range 2 {
		_, l, err := s.open(t.Context(), dir, false)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
	}
	if _, _, err := s.open(t.Context(), dir, false); !errors.Is(err, busy) {
		t.Fatal(err)
	}
	if _, _, err := (spec{name: "../bad"}).open(t.Context(), dir, true); err == nil {
		t.Fatal("traversal")
	}
}

func TestGuard(t *testing.T) {
	g := guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), "", "", "test")
	for _, tc := range []struct {
		host, origin, auth string
		want               int
	}{
		{"localhost:8765", "", "Bearer test", 204}, {"localhost", "https://wrong.invalid", "Bearer test", 403}, {"other", "", "Bearer test", 403}, {"127.0.0.1", "", "", 401},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+"/mcp", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Error(tc, w.Code)
		}
	}
}

func fakeAccounts() []*account {
	return []*account{{label: "my_work", self: func(context.Context) (*tg.User, error) {
		return &tg.User{ID: 12, FirstName: "Test\nUser", Status: &tg.UserStatusOnline{}}, nil
	}},
		{label: "other", self: func(context.Context) (*tg.User, error) { return nil, errors.New("private") }}}
}

func TestAccounts(t *testing.T) {
	if code("get_chat") != "CHAT-ERR-658" {
		t.Fatal(code("get_chat"))
	}
	a := fakeAccounts()
	for _, tc := range []struct {
		name string
		fail bool
	}{{"", false}, {"MY-WORK", false}, {"other", true}, {"missing", true}} {
		text, err := registry[0].call(t.Context(), a, input{Account: tc.name}, nil, nil)
		if (err != nil) != tc.fail || strings.Contains(text, "private") || err != nil && strings.Contains(err.Error(), "private") {
			t.Fatal(tc, text, err)
		}
	}
	if _, err := (tool{}).call(t.Context(), a, input{}, nil, nil); err == nil {
		t.Fatal("ambiguous write")
	}
}

func testServer() *mcp.Server {
	return server(fakeAccounts(), map[string]bool{"get_me": true, "list_accounts": true}, time.Second)
}

func TestStdioHelper(t *testing.T) {
	if os.Getenv("TEST_MCP_CHILD") == "1" {
		if err := testServer().Run(context.Background(), &mcp.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func TestMCP(t *testing.T) {
	for _, kind := range []string{"stdio", "http", "sse"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			var tr mcp.Transport
			if kind == "stdio" {
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStdioHelper$")
				cmd.Env = append(os.Environ(), "TEST_MCP_CHILD=1")
				tr = &mcp.CommandTransport{Command: cmd}
			} else {
				s := testServer()
				get := func(*http.Request) *mcp.Server { return s }
				var h http.Handler = mcp.NewStreamableHTTPHandler(get, &mcp.StreamableHTTPOptions{Stateless: true})
				if kind == "sse" {
					h = mcp.NewSSEHandler(get, nil)
				}
				ts := httptest.NewServer(guard(h, "", "", ""))
				defer ts.Close()
				if kind == "http" {
					tr = &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}
				} else {
					tr = &mcp.SSEClientTransport{Endpoint: ts.URL + "/sse"}
				}
			}
			client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
			cs, err := client.Connect(ctx, tr, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cs.Close()
			list, err := cs.ListTools(ctx, nil)
			if err != nil || len(list.Tools) != 2 {
				t.Fatal(list, err)
			}
			for _, meta := range list.Tools {
				if !meta.Annotations.ReadOnlyHint {
					t.Fatal(meta.Name)
				}
				result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: meta.Name, Arguments: map[string]any{}})
				if err != nil || result.IsError {
					t.Fatal(result, err)
				}
				text := result.Content[0].(*mcp.TextContent).Text
				if !strings.Contains(text, "Test User") || strings.Contains(text, "private") {
					t.Fatal(text)
				}
			}
		})
	}
}

func TestFloodWait(t *testing.T) {
	calls := 0
	next := telegram.InvokeFunc(func(context.Context, bin.Encoder, bin.Decoder) error {
		calls++
		if calls == 1 {
			return tgerr.New(420, "FLOOD_WAIT_1")
		}
		return nil
	})
	if err := flood(time.Second).Handle(next)(t.Context(), nil, nil); err != nil || calls != 2 {
		t.Fatal(calls, err)
	}
	calls = 0
	err := flood(0).Handle(next)(t.Context(), nil, nil)
	if calls != 1 || !strings.Contains(safeError("get_me", err), "Do NOT retry") {
		t.Fatal(calls, err)
	}
}
func TestProxyConfig(t *testing.T) {
	t.Setenv("TELEGRAM_PROXY_HOST_WORK", "127.0.0.1")
	t.Setenv("TELEGRAM_PROXY_PORT_WORK", "1080")
	for _, kind := range []string{"http", "socks4", "socks5", "mtproxy", "unknown"} {
		t.Setenv("TELEGRAM_PROXY_TYPE_WORK", kind)
		r, err := resolver("work")
		if kind == "unknown" || kind == "mtproxy" {
			if err == nil {
				t.Error(kind)
			}
		} else if err != nil || r == nil {
			t.Error(kind, err)
		}
	}
}
func TestFileSession(t *testing.T) {
	dir := t.TempDir()
	s := spec{account: "work"}
	storage, lock, err := s.open(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := storage.StoreSession(t.Context(), []byte("test")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "work.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	if _, _, err := s.open(t.Context(), dir, false); !errors.Is(err, busy) {
		t.Fatal(err)
	}
}
