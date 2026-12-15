// Package setup installs the program: credentials, the HTTP token, the
// background service and MCP client entries.
package setup

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/duongbui234/telegram-mcp-go/internal/config"
	"github.com/duongbui234/telegram-mcp-go/internal/console"
	"github.com/duongbui234/telegram-mcp-go/internal/files"
	"github.com/duongbui234/telegram-mcp-go/internal/state"
	"github.com/duongbui234/telegram-mcp-go/internal/transport"

	"github.com/joho/godotenv"
	"golang.org/x/term"
)

// Usage lists the command line.
const Usage = `telegram-mcp-go menu [--vi|--en]
telegram-mcp-go setup
telegram-mcp-go login [--qr] [--label name]
telegram-mcp-go service install|start|restart|stop|status|uninstall
telegram-mcp-go configure codex|claude-code|claude-desktop
telegram-mcp-go bridge
telegram-mcp-go [--transport stdio|http|sse] [directories...]`

const usage = Usage
const tokenKey = "TELEGRAM_MCP_HTTP_TOKEN"

// Endpoint is where the background service listens.
const Endpoint = "http://127.0.0.1:8765/mcp"

// Commands reports whether args name a management command handled by Manage.
func Commands(args []string) bool {
	return len(args) > 0 && (args[0] == "setup" || args[0] == "configure" || args[0] == "bridge" || args[0] == "service" && !(len(args) == 2 && args[1] == "run"))
}

// Manage runs setup, service, configure and bridge. getenv supplies
// credentials for a non-interactive setup.
func Manage(ctx context.Context, dir string, args []string, getenv func(string) string) error {
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Fprintln(os.Stderr, usage)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	switch {
	case args[0] == "setup" && len(args) == 1:
		return setup(dir, getenv)
	case args[0] == "service" && len(args) == 2 && args[1] != "run":
		return service(ctx, dir, exe, args[1])
	case args[0] == "configure" && len(args) == 2:
		if _, err := HTTPToken(dir); err != nil {
			return err
		}
		if err := configure(ctx, filepath.Dir(dir), exe, args[1], getenv); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Telegram configured. Restart", args[1], "to load the bridge.")
		return nil
	case args[0] == "bridge" && len(args) == 1:
		token, err := HTTPToken(dir)
		if err != nil {
			return err
		}
		return transport.Bridge(ctx, Endpoint, token)
	}
	return errors.New(usage)
}

// ServiceConfig is the configuration of "service run": loopback Streamable
// HTTP with the http.env token, exclusive sessions, read-only unless the
// .env file exposes more.
func ServiceConfig(dir string, environ []string) (config.Config, error) {
	token, err := HTTPToken(dir)
	if err != nil {
		return config.Config{}, err
	}
	if _, err := os.Stat(filepath.Join(dir, ".env")); err != nil {
		return config.Config{}, errors.New("Cannot load service .env")
	}
	cfg, err := config.Load(dir, environ)
	if err != nil {
		return cfg, err
	}
	cfg.HTTPToken, cfg.SharedSessions = token, false
	cfg.Transport, cfg.Host, cfg.Port = "http", "127.0.0.1", "8765"
	if !cfg.Has("TELEGRAM_EXPOSED_TOOLS") {
		cfg.ExposedTools = "read-only"
	}
	return cfg, nil
}

// HTTPToken reads the bearer token from the private http.env file.
func HTTPToken(dir string) (string, error) {
	data, _, err := files.ReadPrivate(filepath.Join(dir, "http.env"), 4096)
	if err != nil {
		return "", errors.New("Run setup and restrict http.env to the current user")
	}
	values, err := godotenv.Unmarshal(string(data))
	v := values[tokenKey]
	if err != nil || len(v) < 32 || strings.ContainsAny(v, " \r\n\t") {
		return "", errors.New("Invalid http.env token")
	}
	return v, nil
}

func setup(dir string, getenv func(string) string) error {
	if err := prepare(dir, getenv); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Configuration ready in", dir, "\nNext: telegram-mcp-go login --qr")
	return nil
}

func prepare(dir string, getenv func(string) string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, ".env")
	values, err := godotenv.Read(path)
	fresh := os.IsNotExist(err)
	if err != nil && !fresh {
		return errors.New("Cannot read .env")
	}
	id, hash := values["TELEGRAM_API_ID"], values["TELEGRAM_API_HASH"]
	if fresh {
		id, hash = getenv("TELEGRAM_API_ID"), getenv("TELEGRAM_API_HASH")
		if id == "" || hash == "" {
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return errors.New("Run setup in a private terminal or set TELEGRAM_API_ID and TELEGRAM_API_HASH")
			}
			fmt.Fprintln(os.Stderr, "Use the application credentials from https://my.telegram.org/apps")
			if id, err = console.Prompt("API ID (hidden): "); err != nil {
				return err
			}
			if hash, err = console.Prompt("API hash (hidden): "); err != nil {
				return err
			}
		}
	}
	if n, e := strconv.ParseInt(id, 10, 32); e != nil || n <= 0 || !config.SafeName(hash) {
		return errors.New("Invalid Telegram API credentials")
	}
	if fresh {
		if err := files.CreatePrivate(path, fmt.Sprintf("TELEGRAM_API_ID=%s\nTELEGRAM_API_HASH=%s\nTELEGRAM_EXPOSED_TOOLS=read-only\n", id, hash)); err != nil {
			return err
		}
	}
	tokenPath := filepath.Join(dir, "http.env")
	if _, err := os.Lstat(tokenPath); os.IsNotExist(err) {
		var key [32]byte
		rand.Read(key[:])
		if err := files.CreatePrivate(tokenPath, fmt.Sprintf("%s=%x\n", tokenKey, key)); err != nil {
			return err
		}
	}
	_, err = HTTPToken(dir)
	return err
}

type clientEntry struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

func checkEntry(raw json.RawMessage, exe string) error {
	var e clientEntry
	if json.Unmarshal(raw, &e) != nil || e.Command != exe || len(e.Args) != 1 || e.Args[0] != "bridge" {
		return errors.New("A different telegram entry exists. Remove it in the client before reconfiguring")
	}
	return nil
}

func configure(ctx context.Context, base, exe, client string, getenv func(string) string) error {
	entry := clientEntry{exe, []string{"bridge"}}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch client {
	case "codex":
		list, err := exec.CommandContext(ctx, "codex", "mcp", "list", "--json").Output()
		if err != nil {
			return fmt.Errorf("Cannot list Codex servers: %w", err)
		}
		var entries []struct {
			Name      string
			Transport json.RawMessage
		}
		if json.Unmarshal(list, &entries) != nil {
			return errors.New("Invalid Codex MCP server list")
		}
		for _, e := range entries {
			if e.Name == "telegram" {
				return checkEntry(e.Transport, exe)
			}
		}
		cmd = exec.CommandContext(ctx, "codex", "mcp", "add", "telegram", "--", exe, "bridge")
	case "claude-code":
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		current, err := os.ReadFile(filepath.Join(cmp.Or(getenv("CLAUDE_CONFIG_DIR"), home), ".claude.json"))
		if err == nil {
			var file struct{ MCPServers map[string]json.RawMessage }
			if json.Unmarshal(current, &file) != nil {
				return errors.New("Invalid Claude Code configuration")
			}
			if old, ok := file.MCPServers["telegram"]; ok {
				return checkEntry(old, exe)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		cmd = exec.CommandContext(ctx, "claude", "mcp", "add-json", "--scope", "user", "telegram", "-")
		cmd.Stdin = bytes.NewReader(data)
	case "claude-desktop":
		path := filepath.Join(base, "Claude", "claude_desktop_config.json")
		return state.Update(ctx, path, func(config map[string]json.RawMessage) error {
			servers := map[string]json.RawMessage{}
			if raw, ok := config["mcpServers"]; ok {
				if json.Unmarshal(raw, &servers) != nil || servers == nil {
					return errors.New("Invalid Claude Desktop mcpServers")
				}
			}
			if prior, ok := servers["telegram"]; ok {
				return checkEntry(prior, exe)
			}
			servers["telegram"] = data
			config["mcpServers"], err = json.Marshal(servers)
			return err
		}, true)
	default:
		return errors.New(usage)
	}
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}
