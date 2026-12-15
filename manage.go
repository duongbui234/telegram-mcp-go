package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
	"golang.org/x/term"
)

const usage = `telegram-mcp-go setup
telegram-mcp-go login [--qr] [--label name]
telegram-mcp-go service install|start|stop|status|uninstall
telegram-mcp-go configure codex|claude-code|claude-desktop
telegram-mcp-go bridge
telegram-mcp-go [--transport stdio|http|sse] [directories...]`

const tokenKey = "TELEGRAM_MCP_HTTP_TOKEN"
const endpoint = "http://127.0.0.1:8765/mcp"

func manage(ctx context.Context, dir string, args []string) error {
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
		return setup(dir)
	case args[0] == "service" && len(args) == 2 && args[1] != "run":
		return service(ctx, dir, exe, args[1])
	case args[0] == "configure" && len(args) == 2:
		if _, err := httpToken(dir); err != nil {
			return err
		}
		if err := configure(ctx, filepath.Dir(dir), exe, args[1]); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Telegram configured. Restart", args[1], "to load the bridge.")
		return nil
	case args[0] == "bridge" && len(args) == 1:
		token, err := httpToken(dir)
		if err != nil {
			return err
		}
		return bridge(ctx, token)
	case args[0] == "service" && len(args) == 2 && args[1] == "run":
		token, err := httpToken(dir)
		if err != nil {
			return err
		}
		if err := godotenv.Load(filepath.Join(dir, ".env")); err != nil {
			return errors.New("Cannot load service .env")
		}
		for k, v := range map[string]string{tokenKey: token, "TELEGRAM_SESSION_LOCK": "exclusive", "TELEGRAM_EXPOSED_TOOLS": env("TELEGRAM_EXPOSED_TOOLS", "read-only")} {
			if err := os.Setenv(k, v); err != nil {
				return err
			}
		}
		if msg := run(ctx, []string{"--transport", "http", "--host", "127.0.0.1", "--port", "8765"}); msg != "" {
			return errors.New(msg)
		}
		return nil
	}
	return errors.New(usage)
}

func createPrivate(path, data string) error {
	f, err := openPrivate(path)
	if err != nil {
		return err
	}
	_, err = f.WriteString(data)
	err = errors.Join(err, f.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}

func httpToken(dir string) (string, error) {
	path := filepath.Join(dir, "http.env")
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 4096 {
		return "", errors.New("Run setup and check http.env permissions")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(st, current) || !privateOwner(f, current) {
		return "", errors.New("Restrict http.env to the current user")
	}
	values, err := godotenv.Parse(io.LimitReader(f, 4097))
	v := values[tokenKey]
	if err != nil || len(v) < 32 || strings.ContainsAny(v, " \r\n\t") {
		return "", errors.New("Invalid http.env token")
	}
	return v, nil
}

func setup(dir string) error {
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
		id, hash = os.Getenv("TELEGRAM_API_ID"), os.Getenv("TELEGRAM_API_HASH")
		if id == "" || hash == "" {
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return errors.New("Run setup in a private terminal or set TELEGRAM_API_ID and TELEGRAM_API_HASH")
			}
			fmt.Fprintln(os.Stderr, "Use the application credentials from https://my.telegram.org/apps")
			if id, err = prompt("API ID (hidden): "); err != nil {
				return err
			}
			if hash, err = prompt("API hash (hidden): "); err != nil {
				return err
			}
		}
	}
	if n, e := strconv.ParseInt(id, 10, 32); e != nil || n <= 0 || !safeName.MatchString(hash) {
		return errors.New("Invalid Telegram API credentials")
	}
	if fresh {
		if err := createPrivate(path, fmt.Sprintf("TELEGRAM_API_ID=%s\nTELEGRAM_API_HASH=%s\nTELEGRAM_EXPOSED_TOOLS=read-only\n", id, hash)); err != nil {
			return err
		}
	}
	tokenPath := filepath.Join(dir, "http.env")
	if _, err := os.Lstat(tokenPath); os.IsNotExist(err) {
		var key [32]byte
		rand.Read(key[:])
		if err := createPrivate(tokenPath, fmt.Sprintf("%s=%x\n", tokenKey, key)); err != nil {
			return err
		}
	}
	if _, err := httpToken(dir); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Configuration ready in", dir, "\nNext: telegram-mcp-go login --qr")
	return nil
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

func configure(ctx context.Context, base, exe, client string) error {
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
		current, err := os.ReadFile(filepath.Join(env("CLAUDE_CONFIG_DIR", home), ".claude.json"))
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
		return updateJSON(ctx, path, func(config map[string]json.RawMessage) error {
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
