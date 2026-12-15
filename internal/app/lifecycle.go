package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/duongbui234/telegram-mcp-go/internal/config"
	"github.com/duongbui234/telegram-mcp-go/internal/console"
	"github.com/duongbui234/telegram-mcp-go/internal/files"
	"github.com/duongbui234/telegram-mcp-go/internal/gate"
	"github.com/duongbui234/telegram-mcp-go/internal/proxy"
	"github.com/duongbui234/telegram-mcp-go/internal/transport"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
)

// newAccount wires one signed-in Telegram account to its gate, file policy
// and configuration. invoker is the only seam to Telegram: production passes
// the connected client, tests pass a fake.
func newAccount(label string, userID int64, invoker tg.Invoker, cfg config.Config, chats gate.Policy, fp *files.Policy) *account {
	api := tg.NewClient(invoker)
	a := &account{label: label, userID: userID, api: api, peers: peers.Options{}.Build(api), cfg: cfg, files: fp}
	a.gate = gate.New(chats, a.peers, func(ctx context.Context) (*tg.User, error) { return a.self(ctx) }, a.alias)
	return a
}

// Serve connects every configured account and serves MCP until ctx ends.
func Serve(ctx context.Context, cfg config.Config) error {
	if err := credentials(cfg); err != nil {
		return err
	}
	switch cfg.Transport {
	case "stdio":
	case "http", "sse":
		n, err := strconv.Atoi(cfg.Port)
		if err != nil || n < 1 || n > 65535 {
			return errors.New("Invalid MCP_PORT")
		}
		if cfg.Host != "localhost" && !net.ParseIP(cfg.Host).IsLoopback() && strings.TrimSpace(cfg.HTTPToken) == "" {
			return errors.New("Non-loopback HTTP requires TELEGRAM_MCP_HTTP_TOKEN")
		}
	default:
		return errors.New("Invalid transport")
	}
	selected, err := exposed(cfg.ExposedTools, registry)
	if err != nil {
		return err
	}
	chats, err := gate.Parse(cfg.AllowedChats, cfg.BlockedChats, cfg.ReadStatusChats)
	if err != nil {
		return err
	}
	fp, err := files.New(cfg.Files, cfg.Dir)
	if err != nil {
		return errors.New("Invalid root or file policy")
	}
	specs, err := cfg.Sessions("")
	if err != nil {
		return errors.New("Invalid session labels")
	}
	dir, err := sessionDir(cfg)
	if err != nil {
		return err
	}
	var tickets *transfers
	if cfg.Transport == "http" {
		tickets = new(transfers)
	}
	events := false
	for _, t := range registry {
		events = events || selected[t.name] && t.usesEvents
	}
	var accounts []*account
	for _, s := range specs {
		storage, lock, err := openSession(ctx, s, dir, cfg.SharedSessions, false)
		if s.Optional && os.IsNotExist(err) {
			continue
		}
		if errors.Is(err, busy) {
			return errors.New("Session in use or no free pool slot")
		}
		if err != nil {
			return errors.New("Invalid or missing session. Check permissions or run login.")
		}
		defer lock.Close()
		opts, err := clientOptions(cfg, s.Account, storage)
		if err != nil {
			return err
		}
		var log *eventLog
		var incoming chan tg.UpdatesClass
		if events {
			if log, err = newEvents(cfg.Events, fp); err != nil {
				return errors.New("Invalid Telegram event configuration")
			}
			defer log.stop()
			incoming = make(chan tg.UpdatesClass, 128)
			opts.UpdateHandler = telegram.UpdateHandlerFunc(func(_ context.Context, u tg.UpdatesClass) error {
				select {
				case incoming <- u:
				default:
					log.reset()
				}
				return nil
			})
		}
		client := telegram.NewClient(cfg.APIID, cfg.APIHash, opts)
		defer client.Close()
		status, err := start(ctx, client)
		if err != nil {
			return err
		}
		if !status.Authorized {
			if s.Optional {
				client.Close()
				continue
			}
			return errors.New("Unauthorized session. Run login with a file session.")
		}
		if err := expected(cfg, s.Account, status.User); err != nil {
			return err
		}
		a := newAccount(s.Account, status.User.ID, client, cfg, chats, fp)
		a.client, a.self, a.transfers, a.events = client, client.Self, tickets, log
		if incoming != nil {
			go a.follow(ctx, client, incoming)
		}
		accounts = append(accounts, a)
		go warm(ctx, a.api, a.peers)
	}
	if len(accounts) == 0 {
		return errors.New("No authorized accounts")
	}
	opts := transport.Options{Transport: cfg.Transport, Host: cfg.Host, Port: cfg.Port, Token: cfg.HTTPToken, AllowedHosts: cfg.AllowedHosts, AllowedOrigins: cfg.AllowedOrigins}
	if tickets != nil {
		opts.Wrap = tickets.routes
	}
	if err := transport.Serve(ctx, server(accounts, selected, cfg.ToolTimeout), opts); err != nil && ctx.Err() == nil {
		return errors.New(safeError("server", err))
	}
	return nil
}

// Login signs one account in from a private terminal and stores its file session.
func Login(ctx context.Context, cfg config.Config, label string, useQR bool) error {
	label = config.Label(label)
	if label == "" || !console.Private() {
		return errors.New("Run login in a private terminal with a valid label")
	}
	if err := credentials(cfg); err != nil {
		return err
	}
	specs, err := cfg.Sessions(label)
	if err != nil {
		return errors.New("Invalid session labels")
	}
	s := specs[0]
	dir, err := sessionDir(cfg)
	if err != nil {
		return err
	}
	storage, lock, err := openSession(ctx, s, dir, false, true)
	if errors.Is(err, busy) {
		return errors.New("Session in use or no free pool slot")
	}
	if err != nil {
		return errors.New("Invalid or missing session. Check permissions or run login.")
	}
	defer lock.Close()
	opts, err := clientOptions(cfg, s.Account, storage)
	if err != nil {
		return err
	}
	var logged qrlogin.LoggedIn
	if useQR {
		d := tg.NewUpdateDispatcher()
		logged = qrlogin.OnLoginToken(d)
		opts.UpdateHandler = d
	}
	client := telegram.NewClient(cfg.APIID, cfg.APIHash, opts)
	defer client.Close()
	status, err := start(ctx, client)
	if err != nil {
		return err
	}
	if !status.Authorized {
		if len(s.Pool) > 0 {
			return errors.New("Unauthorized session. Run login with a file session.")
		}
		a := terminalAuth{auth.CodeOnly("", nil)}
		if useQR {
			q := qrlogin.NewQR(client.API(), cfg.APIID, cfg.APIHash, qrlogin.Options{Migrate: client.MigrateTo, Password: a.Password})
			_, err = q.Auth(ctx, logged, console.ShowQR)
		} else {
			err = auth.NewFlow(a, auth.SendCodeOptions{}).Run(ctx, client.Auth())
		}
		if err != nil {
			return errors.New(safeError("auth_login", err))
		}
		status, err = client.Auth().Status(ctx)
		if err != nil || !status.Authorized {
			return errors.New("Login verification failed")
		}
	}
	if err := expected(cfg, s.Account, status.User); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Telegram login verified.")
	return nil
}

func credentials(cfg config.Config) error {
	if cfg.APIID <= 0 {
		return errors.New("Set TELEGRAM_API_ID to a positive integer")
	}
	if cfg.APIHash == "" {
		return errors.New("Set TELEGRAM_API_HASH")
	}
	return nil
}

func sessionDir(cfg config.Config) (string, error) {
	dir := filepath.Join(cfg.Dir, "sessions")
	if os.MkdirAll(dir, 0700) != nil {
		return "", errors.New("Cannot create sessions directory")
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || os.Chmod(dir, 0700) != nil {
		return "", errors.New("Unsafe sessions directory")
	}
	return dir, nil
}

func clientOptions(cfg config.Config, label string, storage telegram.SessionStorage) (telegram.Options, error) {
	settings := cfg.Account(label)
	resolver, err := proxy.Resolver(settings.Proxy)
	if err != nil {
		return telegram.Options{}, errors.New("Invalid Telegram proxy configuration")
	}
	return telegram.Options{
		SessionStorage: storage,
		Resolver:       resolver,
		Middlewares:    []telegram.Middleware{flood(cfg.FloodThreshold)},
		Device: telegram.DeviceConfig{
			DeviceModel:    settings.DeviceModel,
			SystemVersion:  settings.SystemVersion,
			AppVersion:     settings.AppVersion,
			LangCode:       settings.LangCode,
			SystemLangCode: settings.SystemLangCode,
			LangPack:       settings.LangPack,
		}}, nil
}

func start(ctx context.Context, client *telegram.Client) (*auth.Status, error) {
	startup, cancel := context.WithTimeout(ctx, 60*time.Second)
	err := client.Start(startup, telegram.WithLifetime(ctx))
	cancel()
	if err != nil {
		return nil, errors.New(safeError("auth_start", err))
	}
	status, err := client.Auth().Status(ctx)
	if err != nil {
		return nil, errors.New(safeError("auth_status", err))
	}
	return status, nil
}

func expected(cfg config.Config, label string, u *tg.User) error {
	want := cfg.Account(label).ExpectedUsername
	if want != "" && (u == nil || u.Username == "" || !strings.EqualFold(u.Username, strings.TrimPrefix(want, "@"))) {
		return errors.New("Telegram username mismatch")
	}
	return nil
}

// follow records incoming updates until the client stops.
func (a *account) follow(ctx context.Context, client *telegram.Client, incoming <-chan tg.UpdatesClass) {
	for {
		select {
		case <-client.Done():
			return
		case u := <-incoming:
			if _, lost := u.(*tg.UpdatesTooLong); lost {
				a.events.reset()
				continue
			}
			a.recordUpdates(ctx, u)
		}
	}
}

func warm(ctx context.Context, api *tg.Client, m *peers.Manager) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	dialogs, err := api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{Limit: 100, OffsetPeer: &tg.InputPeerEmpty{}})
	if err == nil {
		if d, ok := dialogs.AsModified(); ok {
			err = m.Apply(ctx, d.GetUsers(), d.GetChats())
		}
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, code("chat_cache"))
	}
}
