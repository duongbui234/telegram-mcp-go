package files

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/duongbui234/telegram-mcp-go/internal/config"
)

func TestScope(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	p := Fixed(dir)
	p.extensions = map[string][]string{"send": {".txt"}}
	s := p.Scope(t.Context(), nil)
	for _, path := range []string{outside, "link.txt", "../a.txt", "*.txt", "foo.exe"} {
		if f, err := s.Open("send", path, 100); err == nil {
			f.Close()
			t.Error(path)
		}
	}
	write := func() error {
		_, err := s.Write("send", "a.txt", false, func(w io.Writer) error { _, e := io.WriteString(w, "test"); return e })
		return err
	}
	if err := write(); err != nil {
		t.Fatal(err)
	}
	if write() == nil {
		t.Fatal("overwrite")
	}
	if _, err := s.Open("send", "a.txt", 3); err == nil {
		t.Fatal("size limit")
	}
	if f, err := s.Open("send", "a.txt", 4); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
	if _, err := Fixed().Scope(t.Context(), nil).Open("send", "a.txt", 0); err == nil {
		t.Fatal("no roots")
	}
	if !p.Contains(filepath.Join(dir, "x")) || p.Contains(outside) {
		t.Fatal("contains")
	}
	if _, _, err := p.ReadGrant(filepath.Join(dir, "a.txt"), 4096); err == nil {
		t.Fatal("grant inside a root")
	}
}

func TestEmptyDownloadDir(t *testing.T) {
	t.Parallel()
	if _, err := New(config.Files{}, ""); err == nil {
		t.Fatal("empty download subdirectory accepted")
	}
}

func TestDownloadAndUpload(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := Fixed(dir).Scope(t.Context(), nil)
	path, err := s.Download("download_media", "", "1.jpg", func(w io.Writer) error { _, e := io.WriteString(w, "x"); return e })
	if err != nil || path != filepath.Join(dir, "downloads", "1.jpg") {
		t.Fatal(path, err)
	}
	if _, err := s.Reserve("../x"); err == nil {
		t.Fatal("bad upload name")
	}
	u, err := s.Reserve("clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if u.Receive("prepare_upload", func(io.Writer) error { return errInvalid }) == nil {
		t.Fatal("failed upload accepted")
	}
	if _, err := os.Stat(filepath.Dir(u.Path)); !os.IsNotExist(err) {
		t.Fatal("upload directory left behind")
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "uploads"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if u, _ = Fixed(other).Scope(t.Context(), nil).Reserve("clip.mp4"); !errors.Is(u.Receive("prepare_upload", func(io.Writer) error { return nil }), ErrUploadSetup) {
		t.Fatal("directory failure not reported as setup")
	}
}
