package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpdate(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "dir", "state.json")
	read := func() (v map[string]int) {
		if err := Update(t.Context(), path, func(m map[string]int) error { v = m; return nil }, false); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if len(read()) != 0 {
		t.Fatal("missing file is not empty")
	}
	if err := Update(t.Context(), path, func(m map[string]int) error { m["a"] = 1; return nil }, true); err != nil {
		t.Fatal(err)
	}
	if read()["a"] != 1 {
		t.Fatal("not saved")
	}
	if err := os.WriteFile(path, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if Update(t.Context(), path, func(map[string]int) error { return nil }, true) == nil {
		t.Fatal("accepted a non-object")
	}
}
