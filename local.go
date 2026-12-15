package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gofrs/flock"
	"github.com/gotd/td/constant"
)

// Each process takes the same lock before changing a file shared by sessions.
func stateFile[T any](ctx context.Context, envKey, name string, change func(map[string]T) error, write bool) error {
	base, e := os.UserConfigDir()
	if e != nil {
		return e
	}
	path := env(envKey, filepath.Join(base, "telegram-mcp-go", name+".json"))
	return updateJSON(ctx, path, change, write)
}

func updateJSON[T any](ctx context.Context, path string, change func(map[string]T) error, write bool) error {
	if path == "" {
		return invalid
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
		return denied
	}
	defer l.Close()
	values := map[string]T{}
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() || st.Size() > 4<<20 {
			return denied
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if json.Unmarshal(b, &values) != nil || values == nil {
			return invalid
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if e = change(values); e != nil || !write {
		return e
	}
	tmp, e := os.CreateTemp(dir, ".telegram-*")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	e = json.NewEncoder(&cappedWriter{tmp, 4 << 20}).Encode(values)
	closeErr := tmp.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

type aliasMap map[string]constant.TDLibPeerID

func (a *account) stateKey() string { return a.label + "_" + strconv.FormatInt(a.userID, 10) }

func aliasKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func (a *account) aliases(ctx context.Context, write bool, fn func(aliasMap) error) error {
	return stateFile(ctx, "TELEGRAM_ALIASES_FILE", "aliases", func(all map[string]aliasMap) error {
		if all[a.stateKey()] == nil {
			all[a.stateKey()] = aliasMap{}
		}
		return fn(all[a.stateKey()])
	}, write)
}

func (r *request) aliasTool() (any, error) {
	key := aliasKey(r.Alias)
	list := aliasMap{}
	write := r.name != "list_contact_aliases"
	if write {
		_, numeric := strconv.ParseInt(key, 10, 64)
		if key == "" || key == "me" || key == "self" || len(key) > 256 || strings.HasPrefix(key, "@") || strings.HasPrefix(key, "+") || numeric == nil || strings.IndexFunc(r.Alias, unicode.IsControl) >= 0 {
			return nil, invalid
		}
	}
	err := r.aliases(r.ctx, write, func(m aliasMap) error {
		switch r.name {
		case "set_contact_alias":
			id := r.peer.TDLibPeerID()
			if old, ok := m[key]; ok && old != id && !r.Replace {
				return actionError("Alias already exists. Use replace=true to change it.")
			}
			m[key] = id
		case "delete_contact_alias":
			if _, ok := m[key]; !ok {
				return invalid
			}
			delete(m, key)
		default:
			for k, id := range m {
				list[k] = id
			}
		}
		return nil
	})
	if err != nil || write {
		return nil, err
	}
	for k, id := range list {
		if _, _, e := r.resolve(r.ctx, strconv.FormatInt(int64(id), 10), 0, false, false); e != nil {
			delete(list, k)
		}
	}
	return list, nil
}

type quota struct {
	Day   string
	Last  int64
	Count int
}

func (r *request) reservePhone() error {
	max, e := strconv.Atoi(env("TELEGRAM_RESOLVE_PHONE_MAX_PER_DAY", "0"))
	if e != nil || max < 0 {
		return invalid
	}
	gap, e := strconv.Atoi(env("TELEGRAM_RESOLVE_PHONE_MIN_INTERVAL_SECONDS", "0"))
	if e != nil || gap < 0 {
		return invalid
	}
	if max == 0 && gap == 0 {
		return nil
	}
	return stateFile(r.ctx, "TELEGRAM_RESOLVE_PHONE_STATE_FILE", "phone-quota", func(all map[string]quota) error {
		now := time.Now().UTC()
		v := all[r.stateKey()]
		if v.Day != now.Format(time.DateOnly) {
			v.Day = now.Format(time.DateOnly)
			v.Count = 0
		}
		if max > 0 && v.Count >= max {
			return actionError("Phone lookup limit reached. Retry after midnight UTC.")
		}
		if now.Unix()-v.Last < int64(gap) {
			return actionError("Phone lookup interval has not elapsed.")
		}
		v.Last = now.Unix()
		v.Count++
		all[r.stateKey()] = v
		return nil
	}, true)
}
