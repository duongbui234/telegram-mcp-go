package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/gofrs/flock"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"golang.org/x/term"
)

func label(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "-", "_")
}

var safeName = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,100}$")

func setting(key, account string) string {
	if v, ok := os.LookupEnv("TELEGRAM_" + key + "_" + strings.ToUpper(account)); ok {
		return v
	}
	return os.Getenv("TELEGRAM_" + key)
}

type spec struct {
	account, name string
	pool          []string
	optional      bool
}

func sessions(login string) ([]spec, error) {
	accounts := map[string]spec{}
	for _, pair := range os.Environ() {
		key, val, _ := strings.Cut(pair, "=")
		if val == "" {
			continue
		}
		for _, typ := range []string{"NAME", "STRING"} {
			suffix, ok := strings.CutPrefix(key, "TELEGRAM_SESSION_"+typ+"_")
			if !ok {
				continue
			}
			id := label(suffix)
			if !safeName.MatchString(id) {
				return nil, errors.New("invalid account label")
			}
			s := accounts[id]
			s.account = id
			if typ == "NAME" {
				s.name = val
			} else {
				s.pool = []string{val}
			}
			accounts[id] = s
		}
	}
	if _, ok := accounts["default"]; !ok {
		s := spec{account: "default", name: os.Getenv("TELEGRAM_SESSION_NAME")}
		s.pool = strings.FieldsFunc(os.Getenv("TELEGRAM_SESSION_STRINGS"), func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == ';' })
		if v := os.Getenv("TELEGRAM_SESSION_STRING"); len(s.pool) == 0 && v != "" {
			s.pool = []string{v}
		}
		s.optional = len(accounts) > 0 && len(s.pool) == 0
		if !s.optional || s.name != "" || login == "default" {
			accounts["default"] = s
		}
	}
	if login != "" {
		if !safeName.MatchString(login) {
			return nil, errors.New("invalid label")
		}
		s := accounts[login]
		s.account = login
		s.optional = false
		return []spec{s}, nil
	}
	var result []spec
	for _, s := range accounts {
		result = append(result, s)
	}
	slices.SortFunc(result, func(a, b spec) int { return strings.Compare(a.account, b.account) })
	return result, nil
}

var busy = errors.New("session busy")

func acquire(dir string, identity []byte, shared bool) (*flock.Flock, error) {
	l := flock.New(filepath.Join(dir, fmt.Sprintf("%x.lock", sha256.Sum256(identity))))
	try := l.TryLock
	if shared {
		try = l.TryRLock
	}
	ok, err := try()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, busy
	}
	return l, nil
}

func (s spec) open(ctx context.Context, dir string, login bool) (session.Storage, *flock.Flock, error) {
	shared := os.Getenv("TELEGRAM_SESSION_LOCK") == "shared" && !login
	if len(s.pool) > 0 {
		for _, token := range s.pool {
			data, err := session.TelethonSession(token)
			if err != nil {
				return nil, nil, err
			}
			mem := new(session.StorageMemory)
			if err = (&session.Loader{Storage: mem}).Save(ctx, data); err != nil {
				return nil, nil, err
			}
			lock, err := acquire(dir, data.AuthKey, shared && len(s.pool) == 1 && os.Getenv("TELEGRAM_SESSION_STRINGS") == "")
			if errors.Is(err, busy) {
				continue
			}
			return mem, lock, err
		}
		return nil, nil, busy
	}
	name := s.name
	if name == "" {
		name = s.account
	}
	if !safeName.MatchString(name) {
		return nil, nil, errors.New("invalid session name")
	}
	path := filepath.Join(dir, strings.TrimSuffix(name, ".json")+".json")
	info, err := os.Lstat(path)
	if err != nil && !(login && os.IsNotExist(err)) {
		return nil, nil, err
	}
	if info != nil && (!info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 && runtime.GOOS != "windows") {
		return nil, nil, errors.New("unsafe session file")
	}
	lock, err := acquire(dir, []byte(path), shared)
	return &session.FileStorage{Path: path}, lock, err
}

type terminalAuth struct{ auth.UserAuthenticator }

func prompt(title string) (string, error) {
	fmt.Fprint(os.Stderr, title)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	defer clear(b)
	return string(b), err
}

func (terminalAuth) Phone(context.Context) (string, error) {
	return prompt("Phone (international format): ")
}

func (terminalAuth) Code(context.Context, *tg.AuthSentCode) (string, error) {
	return prompt("Telegram code: ")
}

func (terminalAuth) Password(context.Context) (string, error) {
	return prompt("Two-step verification password: ")
}
