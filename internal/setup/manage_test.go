package setup

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupAndConfigure(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "telegram-mcp-go")
	vars := map[string]string{"TELEGRAM_API_ID": "12345", "TELEGRAM_API_HASH": "fake-hash"}
	getenv := func(k string) string { return vars[k] }
	if err := setup(dir, getenv); err != nil {
		t.Fatal(err)
	}
	token, err := HTTPToken(dir)
	if err != nil || len(token) < 32 {
		t.Fatal("missing token")
	}
	vars["TELEGRAM_API_HASH"] = "replacement"
	if err := setup(dir, getenv); err != nil {
		t.Fatal(err)
	}
	again, err := HTTPToken(dir)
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
		if err := configure(t.Context(), base, exe, "claude-desktop", getenv); err != nil {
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
	if configure(t.Context(), base, "another", "claude-desktop", getenv) == nil {
		t.Fatal("overwrote another server")
	}
	if err := os.WriteFile(filepath.Join(dir, "http.env"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if setup(dir, getenv) == nil {
		t.Fatal("accepted invalid token")
	}
}

func TestServiceFiles(t *testing.T) {
	t.Parallel()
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
