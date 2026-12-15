package setup

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
