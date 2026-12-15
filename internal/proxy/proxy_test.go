package proxy

import (
	"testing"

	"github.com/duongbui234/telegram-mcp-go/internal/config"
)

func TestResolver(t *testing.T) {
	t.Parallel()
	if r, err := Resolver(config.Proxy{}); r != nil || err != nil {
		t.Fatal("direct connection expected")
	}
	for _, kind := range []string{"http", "socks4", "socks5", "mtproxy", "unknown"} {
		r, err := Resolver(config.Proxy{Type: kind, Host: "127.0.0.1", Port: "1080"})
		if kind == "unknown" || kind == "mtproxy" {
			if err == nil {
				t.Error(kind)
			}
		} else if err != nil || r == nil {
			t.Error(kind, err)
		}
	}
}
