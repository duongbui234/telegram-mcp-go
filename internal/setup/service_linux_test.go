package setup

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duongbui234/telegram-mcp-go/internal/app"
	"github.com/duongbui234/telegram-mcp-go/internal/transport"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestUserService(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "telegram-mcp-go")
	t.Setenv("PATH", base)
	t.Setenv("CALLS", filepath.Join(base, "calls"))
	if err := setup(dir, func(k string) string {
		return map[string]string{"TELEGRAM_API_ID": "1", "TELEGRAM_API_HASH": "sample"}[k]
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "systemctl"), []byte("#!/bin/sh\necho \"$@\" >> \"$CALLS\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(base, "app folder", "bin")
	path, body, err := serviceFile("linux", base, dir, exe)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"install", "install", "start", "restart", "status", "stop", "uninstall"} {
		if err := service(t.Context(), dir, exe, action); err != nil {
			t.Fatal(action, err)
		}
		if action == "install" {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != body {
				t.Fatal("unit file mismatch")
			}
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unit still installed")
	}
	calls, err := os.ReadFile(os.Getenv("CALLS"))
	if err != nil || !strings.Contains(string(calls), "--user disable --now "+unit) {
		t.Fatal("service was not disabled")
	}
	if err := os.WriteFile(path, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"install", "restart", "uninstall"} {
		if service(t.Context(), dir, exe, a) == nil {
			t.Fatal("accepted existing unit")
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "other" {
		t.Fatal("modified existing unit")
	}
	if err := os.Chmod(filepath.Join(dir, "http.env"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := HTTPToken(dir); err == nil {
		t.Fatal("accepted public token")
	}
}

func TestToolAccessMenuRestartsActiveService(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "telegram-mcp-go")
	activeMode := filepath.Join(base, "mode")
	t.Setenv("PATH", base)
	t.Setenv("TEST_MCP_SETTINGS", filepath.Join(dir, ".env"))
	t.Setenv("TEST_MCP_MODE", activeMode)
	if err := os.WriteFile(filepath.Join(base, "systemctl"), []byte(`#!/bin/sh
if [ "$1 $2 $3" = "--user --no-pager restart" ]; then
  while IFS== read -r key value; do
    if [ "$key" = TELEGRAM_EXPOSED_TOOLS ]; then printf '%s' "$value" > "$TEST_MCP_MODE"; fi
  done < "$TEST_MCP_SETTINGS"
fi
`), 0700); err != nil {
		t.Fatal(err)
	}
	if err := prepare(dir, func(key string) string {
		return map[string]string{"TELEGRAM_API_ID": "1", "TELEGRAM_API_HASH": "sample"}[key]
	}); err != nil {
		t.Fatal(err)
	}
	token, err := HTTPToken(dir)
	if err != nil {
		t.Fatal(err)
	}

	servers := map[string]*mcp.Server{}
	for _, mode := range []string{"all", "read-only"} {
		count, err := app.ExposedToolCount(mode)
		if err != nil {
			t.Fatal(err)
		}
		server := mcp.NewServer(&mcp.Implementation{Name: "telegram-mcp-go", Version: "test"}, nil)
		for i := range count {
			mcp.AddTool(server, &mcp.Tool{Name: fmt.Sprintf("tool_%d", i)},
				func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
					return nil, nil, nil
				})
		}
		servers[mode] = server
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		if data, err := os.ReadFile(activeMode); err == nil {
			return servers[string(data)]
		}
		return servers["read-only"]
	}, &mcp.StreamableHTTPOptions{Stateless: true})
	httpServer := httptest.NewServer(transport.Guard(handler, "", "", token))
	defer httpServer.Close()

	exe := filepath.Join(base, "telegram-mcp-go")
	if err := service(t.Context(), dir, exe, "install"); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ input, mode string }{{"2\n", "all"}, {"1\n", "read-only"}} {
		var out bytes.Buffer
		m := terminalMenu{dir: dir, exe: exe, endpoint: httpServer.URL, input: bufio.NewReader(strings.NewReader(step.input)), out: &out}
		if err := m.changeToolAccess(t.Context()); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(activeMode); err != nil || string(data) != step.mode {
			t.Fatalf("the active service did not load mode %q", step.mode)
		}
		if !strings.Contains(out.String(), "Service: connected") {
			t.Fatal(out.String())
		}
	}
}

func TestMenuRestartsServiceAfterTokenChange(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "telegram-mcp-go")
	restarted := filepath.Join(base, "restarted")
	t.Setenv("PATH", base)
	t.Setenv("RESTARTED", restarted)
	script := "#!/bin/sh\nif [ \"$*\" = '--user --no-pager restart telegram-mcp-go.service' ]; then : > \"$RESTARTED\"; fi\n"
	if err := os.WriteFile(filepath.Join(base, "systemctl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if err := prepare(dir, func(key string) string {
		return map[string]string{"TELEGRAM_API_ID": "1", "TELEGRAM_API_HASH": "sample"}[key]
	}); err != nil {
		t.Fatal(err)
	}
	token, err := HTTPToken(dir)
	if err != nil {
		t.Fatal(err)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "telegram-mcp-go", Version: "test"}, nil)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	oldService := transport.Guard(handler, "", "", "old-token")
	newService := transport.Guard(handler, "", "", token)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := os.Stat(restarted); err == nil {
			newService.ServeHTTP(w, r)
			return
		}
		oldService.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	exe := filepath.Join(base, "telegram-mcp-go")
	if err := service(t.Context(), dir, exe, "install"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	menu := terminalMenu{dir: dir, exe: exe, endpoint: httpServer.URL, out: &out}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := menu.startService(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Service: connected") {
		t.Fatal(out.String())
	}
	if current, err := HTTPToken(dir); err != nil || current != token {
		t.Fatal("service restart changed the token on disk")
	}
	if err := os.Remove(restarted); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	menu.input = bufio.NewReader(strings.NewReader("0\n"))
	if err := menu.firstRun(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Choose an app") {
		t.Fatal(out.String())
	}
	if err := os.Remove(restarted); err != nil {
		t.Fatal(err)
	}
	unitPath, _, err := serviceFile("linux", base, dir, exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unitPath, []byte("different service"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := menu.startService(ctx); err == nil || !strings.Contains(err.Error(), "different service definition") {
		t.Fatalf("managed service check: %v", err)
	}
	if _, err := os.Stat(restarted); !os.IsNotExist(err) {
		t.Fatal("restarted a service with a different definition")
	}
}
