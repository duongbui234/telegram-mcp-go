package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	t.Parallel()
	if len(splitRoots("C:/one;D:/two,/three:/four")) != 4 {
		t.Fatal("root separators")
	}
	c, err := parse("/private", map[string]string{
		"TELEGRAM_API_ID": "12", "TELEGRAM_TOOL_TIMEOUT_SECONDS": "5", "TELEGRAM_PROXY_HOST": "a", "TELEGRAM_PROXY_HOST_WORK": "b",
		"TELEGRAM_SESSION_STRING_WORK": "s", "TELEGRAM_FILE_EXTENSIONS": "send_file:.txt,.PDF",
	})
	if err != nil || c.APIID != 12 || c.ToolTimeout != 5*time.Second || c.Events.FeedFile != filepath.Join("/private", "incoming_feed.jsonl") {
		t.Fatal(c, err)
	}
	if c.Account("work").Proxy.Host != "b" || c.Account("home").Proxy.Host != "a" || c.Files.Extensions["send_file"][1] != ".pdf" {
		t.Fatal("per-account settings")
	}
	s, err := c.Sessions("")
	if err != nil || len(s) != 1 || s[0].Account != "work" {
		t.Fatal(s, err)
	}
	if c, _ := parse("/p", map[string]string{"TELEGRAM_TRANSCRIBE": ""}); c.Speech.Mode != "" {
		t.Fatal("empty TELEGRAM_TRANSCRIBE must stay off")
	}
	if c, _ := parse("/p", map[string]string{}); c.Speech.Mode != "on-demand" || c.ExposedTools != "all" || c.Has("TELEGRAM_EXPOSED_TOOLS") {
		t.Fatal("defaults")
	}
	for _, bad := range []map[string]string{{"TELEGRAM_SESSION_LOCK": "x"}, {"TELEGRAM_EVENT_LOG_SIZE": "-1"}, {"TELEGRAM_FILE_EXTENSIONS": "x"}, {"TELEGRAM_SERVER_ROOTS_ONLY": "maybe"}} {
		if _, err := parse("/private", bad); err == nil {
			t.Error(bad)
		}
	}
}
