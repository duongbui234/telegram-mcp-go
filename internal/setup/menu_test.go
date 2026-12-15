package setup

import (
	"bufio"
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestMenuNavigation(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"v\n2\n4\n0\n", "v\n2\n4\n"} {
		var output bytes.Buffer
		bin := filepath.Join(t.TempDir(), "Telegram MCP Go")
		menu := terminalMenu{dir: t.TempDir(), exe: bin, input: bufio.NewReader(strings.NewReader(input)), out: &output}
		if err := menu.run(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"Set up and connect", "Kết nối thêm ứng dụng", "Trong T3 Code", "bridge"} {
			if !strings.Contains(output.String(), text) {
				t.Errorf("menu output missing %q", text)
			}
		}
	}
}
