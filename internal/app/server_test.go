package app

import (
	"context"
	"encoding/base64"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duongbui234/telegram-mcp-go/internal/config"
	"github.com/duongbui234/telegram-mcp-go/internal/transport"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestExposure(t *testing.T) {
	t.Parallel()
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

func TestPool(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	data := make([]byte, 263)
	data[0] = 2
	first := "1" + base64.URLEncoding.EncodeToString(data)
	data[8] = 1
	second := "1" + base64.URLEncoding.EncodeToString(data)
	s := config.Session{Pool: []string{first, first, second}, Pooled: true}
	for range 2 {
		_, l, err := openSession(t.Context(), s, dir, false, false)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
	}
	if _, _, err := openSession(t.Context(), s, dir, false, false); !errors.Is(err, busy) {
		t.Fatal(err)
	}
	if _, _, err := openSession(t.Context(), config.Session{Name: "../bad"}, dir, false, true); err == nil {
		t.Fatal("traversal")
	}
}

func fakeAccounts() []*account {
	return []*account{{label: "my_work", self: func(context.Context) (*tg.User, error) {
		return &tg.User{ID: 12, FirstName: "Test\nUser", Status: &tg.UserStatusOnline{}}, nil
	}},
		{label: "other", self: func(context.Context) (*tg.User, error) { return nil, errors.New("private") }}}
}

func TestAccounts(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
				ts := httptest.NewServer(transport.Guard(h, "", "", ""))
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
	t.Parallel()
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
func TestFileSession(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := config.Session{Account: "work"}
	storage, lock, err := openSession(t.Context(), s, dir, false, true)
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
	if _, _, err := openSession(t.Context(), s, dir, false, false); !errors.Is(err, busy) {
		t.Fatal(err)
	}
}

func TestValidationBeforeGate(t *testing.T) {
	t.Parallel()
	a := testAccount(t, func(context.Context, bin.Encoder, bin.Decoder) error { return denied })
	a.gate.SetPolicy(chatPolicy(t, "42", ""))
	// An out-of-range max_id is invalid before the chat is checked.
	if _, e := runTool(t, a, "delete_chat_history", input{ChatID: "99", MaxID: math.MaxInt32 + 1}); !errors.Is(e, invalid) && (e == nil || !strings.Contains(e.Error(), "VALIDATION-001")) {
		t.Fatal(e)
	}
	// Slow mode values are checked by the handler, after the gate.
	if _, e := runTool(t, a, "toggle_slow_mode", input{ChatID: "99", Seconds: 7200}); e == nil || strings.Contains(e.Error(), "VALIDATION-001") {
		t.Fatal(e)
	}
}
