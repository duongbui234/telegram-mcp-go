package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/duongbui234/telegram-mcp-go/internal/config"
	"github.com/duongbui234/telegram-mcp-go/internal/console"
	"github.com/gofrs/flock"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
)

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

// openSession loads one account's session and locks it so two processes never
// drive the same session. With shared, read locks let processes share a file
// session or a single session string; pool slots are always exclusive. With
// create, a missing file session is created (login).
func openSession(ctx context.Context, s config.Session, dir string, shared, create bool) (session.Storage, *flock.Flock, error) {
	if len(s.Pool) > 0 {
		for _, token := range s.Pool {
			data, err := session.TelethonSession(token)
			if err != nil {
				return nil, nil, err
			}
			mem := new(session.StorageMemory)
			if err = (&session.Loader{Storage: mem}).Save(ctx, data); err != nil {
				return nil, nil, err
			}
			lock, err := acquire(dir, data.AuthKey, shared && len(s.Pool) == 1 && !s.Pooled)
			if errors.Is(err, busy) {
				continue
			}
			return mem, lock, err
		}
		return nil, nil, busy
	}
	name := s.Name
	if name == "" {
		name = s.Account
	}
	if !config.SafeName(name) {
		return nil, nil, errors.New("invalid session name")
	}
	path := filepath.Join(dir, strings.TrimSuffix(name, ".json")+".json")
	info, err := os.Lstat(path)
	if err != nil && !(create && os.IsNotExist(err)) {
		return nil, nil, err
	}
	if info != nil && (!info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 && runtime.GOOS != "windows") {
		return nil, nil, errors.New("unsafe session file")
	}
	lock, err := acquire(dir, []byte(path), shared)
	return &session.FileStorage{Path: path}, lock, err
}

type terminalAuth struct{ auth.UserAuthenticator }

func (terminalAuth) Phone(context.Context) (string, error) {
	return console.Prompt("Phone (international format): ")
}

func (terminalAuth) Code(context.Context, *tg.AuthSentCode) (string, error) {
	return console.Prompt("Telegram code: ")
}

func (terminalAuth) Password(context.Context) (string, error) {
	return console.Prompt("Two-step verification password: ")
}
