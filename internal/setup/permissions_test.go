package setup

import (
	"bufio"
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duongbui234/telegram-mcp-go/internal/files"
	"github.com/joho/godotenv"
)

func TestWithToolAccess(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		before string
		after  string
	}{
		{
			name:   "preserve comments and CRLF",
			before: "# settings\r\nexport TELEGRAM_EXPOSED_TOOLS=\"read-only\"  # access\r\nOTHER=keep\r\n",
			after:  "# settings\r\nexport TELEGRAM_EXPOSED_TOOLS=all  # access\r\nOTHER=keep\r\n",
		},
		{
			name:   "add missing setting",
			before: "OTHER=keep",
			after:  "OTHER=keep\nTELEGRAM_EXPOSED_TOOLS=all\n",
		},
		{
			name:   "preserve multiline value",
			before: "OTHER='unchanged\nTELEGRAM_EXPOSED_TOOLS=read-only\ntext'\n",
			after:  "OTHER='unchanged\nTELEGRAM_EXPOSED_TOOLS=read-only\ntext'\nTELEGRAM_EXPOSED_TOOLS=all\n",
		},
		{
			name:   "preserve dependent values",
			before: "TELEGRAM_EXPOSED_TOOLS=read-only\nOTHER=$TELEGRAM_EXPOSED_TOOLS\n",
			after:  "TELEGRAM_EXPOSED_TOOLS=read-only\nOTHER=$TELEGRAM_EXPOSED_TOOLS\nTELEGRAM_EXPOSED_TOOLS=all\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := withToolAccess(tc.before, "all")
			if err != nil || got != tc.after {
				t.Fatalf("got %q, %v", got, err)
			}
			if got, err := withToolAccess(got, "all"); err != nil || got != tc.after {
				t.Fatal("repeating the same choice changed the file")
			}
		})
	}
	if _, err := withToolAccess("OTHER='unterminated", "all"); err == nil {
		t.Fatal("updated an invalid .env")
	}
}

func TestToolAccessMenu(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := files.CreatePrivate(path, "TELEGRAM_EXPOSED_TOOLS=read-only\nOTHER=keep\n"); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		input, mode string
	}{{"2", "all"}, {"0", "all"}, {"1", "read-only"}} {
		var out bytes.Buffer
		m := terminalMenu{dir: dir, input: bufio.NewReader(strings.NewReader("6\n" + step.input + "\n0\n")), out: &out, vi: true}
		if err := m.run(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "6  Quyền truy cập") || !strings.Contains(out.String(), "Tất cả tool") {
			t.Fatal(out.String())
		}
		data, _, err := files.ReadPrivate(path, 4096)
		if err != nil {
			t.Fatal(err)
		}
		values, err := godotenv.Unmarshal(string(data))
		if err != nil || values["TELEGRAM_EXPOSED_TOOLS"] != step.mode || values["OTHER"] != "keep" {
			t.Fatalf("unexpected permissions after selecting %s", step.input)
		}
	}
}
