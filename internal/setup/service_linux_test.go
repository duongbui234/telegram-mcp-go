package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	for _, action := range []string{"install", "install", "start", "status", "stop", "uninstall"} {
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
	for _, a := range []string{"install", "uninstall"} {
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
