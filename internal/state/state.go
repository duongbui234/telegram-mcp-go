// Package state updates small JSON files shared by several processes, such as
// contact aliases, phone lookup quotas and client configuration files.
package state

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/duongbui234/telegram-mcp-go/internal/fail"
	"github.com/gofrs/flock"
)

const limit = 4 << 20

// Update loads path as a JSON object, lets change edit it and, when write is
// set, replaces the file atomically. Every process takes the same lock first.
// A missing file reads as an empty object.
func Update[T any](ctx context.Context, path string, change func(map[string]T) error, write bool) error {
	if path == "" {
		return fail.Invalid
	}
	if !write {
		if _, e := os.Stat(path); os.IsNotExist(e) {
			return change(map[string]T{})
		}
	}
	dir := filepath.Dir(path)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	l := flock.New(path + ".lock")
	ok, e := l.TryLockContext(ctx, 25*time.Millisecond)
	if e != nil {
		return e
	}
	if !ok {
		return fail.Denied
	}
	defer l.Close()
	values := map[string]T{}
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() || st.Size() > limit {
			return fail.Denied
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if json.Unmarshal(b, &values) != nil || values == nil {
			return fail.Invalid
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if e = change(values); e != nil || !write {
		return e
	}
	b, e := json.Marshal(values)
	if e != nil {
		return e
	}
	if len(b) > limit {
		return errors.New("state file too large")
	}
	tmp, e := os.CreateTemp(dir, ".telegram-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(append(b, '\n'))
	if closeErr := tmp.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp.Name(), path)
}
