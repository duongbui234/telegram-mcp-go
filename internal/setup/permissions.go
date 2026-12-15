package setup

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/duongbui234/telegram-mcp-go/internal/app"
	"github.com/duongbui234/telegram-mcp-go/internal/files"
	"github.com/duongbui234/telegram-mcp-go/internal/transport"
	"github.com/joho/godotenv"
)

const toolAccessKey = "TELEGRAM_EXPOSED_TOOLS"

func (m *terminalMenu) changeToolAccess(ctx context.Context) error {
	m.say("\n1  Read-only\n2  All tools (includes sending, deleting and managing chats)\n0  Back",
		"\n1  Chỉ đọc\n2  Tất cả tool (gồm gửi, xoá và quản trị chat)\n0  Quay lại")
	choice, err := m.choose()
	if err != nil {
		return err
	}
	var mode string
	switch choice {
	case "1":
		mode = "read-only"
	case "2":
		mode = "all"
	case "", "0", "q":
		return nil
	default:
		return errors.New("Choose 1, 2 or 0")
	}

	if err := saveToolAccess(filepath.Join(m.dir, ".env"), mode); err != nil {
		return err
	}
	m.say("Saved tool permissions as %s.", "Đã lưu quyền truy cập ở chế độ %s.", mode)

	if _, err := m.check(ctx); err != nil && !errors.Is(err, transport.ErrUnauthorized) {
		m.say("The new permissions take effect at the next service start.", "Quyền mới có hiệu lực khi dịch vụ khởi động.")
		return nil
	}
	if err := service(ctx, m.dir, m.exe, "restart"); err != nil {
		return fmt.Errorf("settings saved, could not restart the service: %w", err)
	}
	count, err := m.waitForService(ctx)
	if err != nil {
		return err
	}
	expected, err := app.ExposedToolCount(mode)
	if err != nil {
		return err
	}
	if count != expected {
		return fmt.Errorf("service exposes %d tools, expected %d. Check for a %s environment override", count, expected, toolAccessKey)
	}
	m.showStatus(count, nil)
	m.say("Reconnect your MCP client to load the new tool list.", "Kết nối lại MCP client để nạp danh sách tool mới.")
	return nil
}

var toolAccessLine = regexp.MustCompile(`(?mi)^[ \t]*(?:export[ \t]+)?(TELEGRAM_EXPOSED_TOOLS)[ \t]*[:=][ \t]*([^\r\n \t#]+)`)

func withToolAccess(data, mode string) (string, error) {
	if mode != "all" && mode != "read-only" {
		return "", errors.New("Invalid tool permissions")
	}
	vars, err := godotenv.Unmarshal(data)
	if err != nil {
		return "", errors.New("Cannot parse .env")
	}
	key := toolAccessKey
	if runtime.GOOS == "windows" {
		var found string
		for name := range vars {
			if strings.EqualFold(name, key) {
				if found != "" {
					return "", errors.New("Multiple spellings of TELEGRAM_EXPOSED_TOOLS in .env")
				}
				found = name
			}
		}
		if found != "" {
			key = found
		}
	}
	if vars[key] == mode {
		return data, nil
	}

	// Verify the parsed values so a line inside a quoted value is never edited.
	unchanged := func(updated string) bool {
		next, err := godotenv.Unmarshal(updated)
		return err == nil && maps.Equal(vars, next)
	}
	vars[key] = mode
	locations := toolAccessLine.FindAllStringSubmatchIndex(data, -1)
	for i := len(locations) - 1; i >= 0; i-- {
		loc := locations[i]
		if data[loc[2]:loc[3]] == key {
			updated := data[:loc[4]] + mode + data[loc[5]:]
			if unchanged(updated) {
				return updated, nil
			}
			break
		}
	}
	eol := "\n"
	if strings.Contains(data, "\r\n") {
		eol = "\r\n"
	}
	if data != "" && !strings.HasSuffix(data, "\n") {
		data += eol
	}
	updated := data + key + "=" + mode + eol
	if !unchanged(updated) {
		return "", errors.New("Cannot update tool permissions in .env")
	}
	return updated, nil
}

func saveToolAccess(path, mode string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return errors.New("Run setup before changing tool permissions")
	}
	data, original, err := files.ReadPrivate(path, 1<<20)
	if err != nil {
		return errors.New("Cannot read a private .env file")
	}
	updated, err := withToolAccess(string(data), mode)
	if err != nil || updated == string(data) {
		return err
	}
	tmp := filepath.Join(filepath.Dir(path), ".env-"+rand.Text())
	if err := files.CreatePrivate(tmp, updated); err != nil {
		return err
	}
	defer os.Remove(tmp)
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(original, current) || original.Size() != current.Size() || !original.ModTime().Equal(current.ModTime()) {
		return errors.New(".env changed while saving tool permissions")
	}
	return os.Rename(tmp, path)
}
