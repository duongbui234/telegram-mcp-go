package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetupAndConfigure(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "telegram-mcp-go")
	t.Setenv("TELEGRAM_API_ID", "12345")
	t.Setenv("TELEGRAM_API_HASH", "fake-hash")
	if err := setup(dir); err != nil {
		t.Fatal(err)
	}
	token, err := httpToken(dir)
	if err != nil || len(token) < 32 {
		t.Fatal("missing token")
	}
	t.Setenv("TELEGRAM_API_HASH", "replacement")
	if err := setup(dir); err != nil {
		t.Fatal(err)
	}
	again, err := httpToken(dir)
	data, e := os.ReadFile(filepath.Join(dir, ".env"))
	if err != nil || e != nil || token != again || !strings.Contains(string(data), "fake-hash") || !strings.Contains(string(data), "TELEGRAM_EXPOSED_TOOLS=read-only") {
		t.Fatal("setup changed credentials or permissions")
	}
	exe := filepath.Join(base, "a folder", "telegram-mcp-go")
	path := filepath.Join(base, "Claude", "claude_desktop_config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"preferences":{"other":123},"mcpServers":{"existing":{"command":"keep"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := configure(t.Context(), base, exe, "claude-desktop"); err != nil {
			t.Fatal(err)
		}
	}
	data, err = os.ReadFile(path)
	var config struct {
		Preferences map[string]int
		MCPServers  map[string]json.RawMessage
	}
	if err != nil || json.Unmarshal(data, &config) != nil || config.Preferences["other"] != 123 || len(config.MCPServers) != 2 || checkEntry(config.MCPServers["telegram"], exe) != nil || strings.Contains(string(data), token) {
		t.Fatal("unexpected desktop config")
	}
	if configure(t.Context(), base, "another", "claude-desktop") == nil {
		t.Fatal("overwrote another server")
	}
	if err := os.WriteFile(filepath.Join(dir, "http.env"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if setup(dir) == nil {
		t.Fatal("accepted invalid token")
	}
}

func TestBridge(t *testing.T) {
	s := testServer()
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true})
	ts := httptest.NewServer(guard(handler, "", "", "secret"))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, local := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- relay(ctx, local, ts.URL+"/mcp", "secret") }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "bridge-test", Version: "1"}, nil).Connect(ctx, client, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatal(err)
	}
	v, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_me"})
	if err != nil || v.IsError || !strings.Contains(v.Content[0].(*mcp.TextContent).Text, "Test User") {
		t.Fatal(err)
	}
	cs.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("bridge did not exit")
	}
}

func TestServiceFiles(t *testing.T) {
	home := t.TempDir()
	exe := "/a folder/100% & $test/telegram-mcp-go"
	_, linux, e := serviceFile("linux", home, home, exe)
	if e != nil || !strings.Contains(linux, `ExecStart="/a folder/100%% & $$test/telegram-mcp-go" service run`) {
		t.Fatal(linux, e)
	}
	_, mac, e := serviceFile("darwin", home, home, exe)
	var info struct {
		Args []string `xml:"dict>array>string"`
	}
	if e != nil || xml.Unmarshal([]byte(mac), &info) != nil || strings.Join(info.Args, " ") != exe+" service run" {
		t.Fatal(mac, e)
	}
	if _, _, e := serviceFile("linux", home, home, "bad\npath"); e == nil {
		t.Fatal("invalid path accepted")
	}
	if e := service(t.Context(), home, exe, "invalid"); e == nil {
		t.Fatal("invalid action accepted")
	}
}
