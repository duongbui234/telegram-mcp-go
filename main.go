package main

import (
	"context"

	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
	"github.com/joho/godotenv"
	"golang.org/x/term"
	"rsc.io/qr"
)

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

func boolean(key string) (bool, error) { return strconv.ParseBool(env(key, "false")) }

func seconds(key string, def int) (time.Duration, error) {
	n, err := strconv.ParseInt(env(key, strconv.Itoa(def)), 10, 32)
	return time.Duration(max(n, 0)) * time.Second, err
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	result := run(ctx, os.Args[1:])
	cancel()
	if result != "" {
		fmt.Fprintln(os.Stderr, result)
		os.Exit(1)
	}
}

func showQR(_ context.Context, token qrlogin.Token) error {
	c, err := qr.Encode(token.URL(), qr.M)
	if err != nil {
		return err
	}
	var out strings.Builder
	for y := -4; y < c.Size+4; y += 2 {
		for x := -4; x < c.Size+4; x++ {
			i := 0
			if c.Black(x, y) {
				i++
			}
			if c.Black(x, y+1) {
				i += 2
			}
			out.WriteString([]string{"█", "▄", "▀", " "}[i])
		}
		out.WriteByte('\n')
	}
	_, err = fmt.Fprint(os.Stderr, "\033[97;40m", out.String(), "\033[0m")
	return err
}

func run(ctx context.Context, args []string) string {
	base, err := os.UserConfigDir()
	if err != nil {
		return "Cannot locate user config"
	}
	configDir := filepath.Join(base, "telegram-mcp-go")
	if len(args) > 0 {
		switch args[0] {
		case "setup", "service", "configure", "bridge":
			if err := manage(ctx, configDir, args); err != nil {
				return err.Error()
			}
			return ""
		}
	}
	if err := godotenv.Load(filepath.Join(configDir, ".env")); err != nil && !os.IsNotExist(err) {
		return "Cannot load .env"
	}
	login := len(args) > 0 && args[0] == "login"
	if login {
		args = args[1:]
	}
	fs := flag.NewFlagSet("telegram-mcp-go", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	transport := fs.String("transport", "stdio", "stdio, http or sse")
	host := fs.String("host", env("MCP_HOST", "127.0.0.1"), "HTTP bind address")
	port := fs.String("port", env("MCP_PORT", "8765"), "HTTP port")
	var loginLabel string
	var useQR bool
	if login {
		fs.StringVar(&loginLabel, "label", "default", "account label")
		fs.BoolVar(&useQR, "qr", false, "scan a QR code")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(os.Stderr)
			fmt.Fprintln(os.Stderr, usage)
			fs.PrintDefaults()
			return ""
		}
		return "Invalid arguments. Use --help or login --help."
	}
	if login {
		loginLabel = label(loginLabel)
		if loginLabel == "" || fs.NArg() != 0 || !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
			return "Run login in a private terminal with a valid label"
		}
	}
	id, err := strconv.ParseInt(os.Getenv("TELEGRAM_API_ID"), 10, 32)
	if err != nil || id <= 0 {
		return "Set TELEGRAM_API_ID to a positive integer"
	}
	hash := strings.TrimSpace(os.Getenv("TELEGRAM_API_HASH"))
	if hash == "" {
		return "Set TELEGRAM_API_HASH"
	}
	token := os.Getenv("TELEGRAM_MCP_HTTP_TOKEN")
	switch *transport {
	case "stdio":
	case "http", "sse":
		n, err := strconv.Atoi(*port)
		if err != nil || n < 1 || n > 65535 {
			return "Invalid MCP_PORT"
		}
		if *host != "localhost" && !net.ParseIP(*host).IsLoopback() && strings.TrimSpace(token) == "" {
			return "Non-loopback HTTP requires TELEGRAM_MCP_HTTP_TOKEN"
		}
	default:
		return "Invalid transport"
	}
	selected, err := exposed(env("TELEGRAM_EXPOSED_TOOLS", "all"), registry)
	if err != nil {
		return err.Error()
	}
	timeout, err := seconds("TELEGRAM_TOOL_TIMEOUT_SECONDS", 55)
	if err != nil {
		return "Invalid tool timeout"
	}
	threshold, err := seconds("TELEGRAM_FLOOD_SLEEP_THRESHOLD", 60)
	if err != nil {
		return "Invalid flood threshold"
	}
	var p policy
	if p.allow, err = parseChats(os.Getenv("TELEGRAM_ALLOWED_CHAT_IDS"), false); err != nil {
		return "Invalid TELEGRAM_ALLOWED_CHAT_IDS"
	}
	if p.block, err = parseChats(os.Getenv("TELEGRAM_BLOCKED_CHAT_IDS"), false); err != nil {
		return "Invalid TELEGRAM_BLOCKED_CHAT_IDS"
	}
	if p.readStatus, err = parseChats(os.Getenv("TELEGRAM_READ_STATUS_CHAT_IDS"), true); err != nil {
		return "Invalid TELEGRAM_READ_STATUS_CHAT_IDS"
	}
	files, err := fileConfig(fs.Args())
	if err != nil {
		return "Invalid root or file policy"
	}
	if mode := env("TELEGRAM_SESSION_LOCK", "exclusive"); mode != "exclusive" && mode != "shared" {
		return "Invalid TELEGRAM_SESSION_LOCK"
	}
	specs, err := sessions(loginLabel)
	if err != nil {
		return "Invalid session labels"
	}
	dir := filepath.Join(configDir, "sessions")
	if os.MkdirAll(dir, 0700) != nil {
		return "Cannot create sessions directory"
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || os.Chmod(dir, 0700) != nil {
		return "Unsafe sessions directory"
	}
	var tickets *transfers
	if *transport == "http" {
		tickets = new(transfers)
	}
	var accounts []*account
	for _, s := range specs {
		proxy, err := resolver(s.account)
		if err != nil {
			return "Invalid Telegram proxy configuration"
		}
		storage, lock, err := s.open(ctx, dir, login)
		if s.optional && os.IsNotExist(err) {
			continue
		}
		if errors.Is(err, busy) {
			return "Session in use or no free pool slot"
		}
		if err != nil {
			return "Invalid or missing session. Check permissions or run login."
		}
		defer lock.Close()
		opts := telegram.Options{
			SessionStorage: storage,
			Resolver:       proxy,
			Middlewares:    []telegram.Middleware{flood(threshold)},
			Device: telegram.DeviceConfig{
				DeviceModel:    setting("DEVICE_MODEL", s.account),
				SystemVersion:  setting("SYSTEM_VERSION", s.account),
				AppVersion:     setting("APP_VERSION", s.account),
				LangCode:       setting("LANG_CODE", s.account),
				SystemLangCode: setting("SYSTEM_LANG_CODE", s.account),
				LangPack:       setting("LANG_PACK", s.account),
			}}
		var log *eventLog
		var incoming chan tg.UpdatesClass
		if !login && (selected["wait_for_events"] || selected["wait_for_new_message"] || selected["wait_for_settled_message"] || selected["enable_incoming_feed"] || selected["incoming_feed_status"] || selected["disable_incoming_feed"]) {
			log, err = newEvents(files.roots...)
			if err != nil {
				return "Invalid Telegram event configuration"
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
		var logged qrlogin.LoggedIn
		if useQR {
			d := tg.NewUpdateDispatcher()
			logged = qrlogin.OnLoginToken(d)
			opts.UpdateHandler = d
		}
		client := telegram.NewClient(int(id), hash, opts)
		defer client.Close()
		startup, cancel := context.WithTimeout(ctx, 60*time.Second)
		err = client.Start(startup, telegram.WithLifetime(ctx))
		cancel()
		if err != nil {
			return safeError("auth_start", err)
		}
		status, err := client.Auth().Status(ctx)
		if err != nil {
			return safeError("auth_status", err)
		}
		if !status.Authorized {
			if s.optional {
				client.Close()
				continue
			}
			if !login || len(s.pool) > 0 {
				return "Unauthorized session. Run login with a file session."
			}
			a := terminalAuth{auth.CodeOnly("", nil)}
			if useQR {
				q := qrlogin.NewQR(client.API(), int(id), hash, qrlogin.Options{Migrate: client.MigrateTo, Password: a.Password})
				_, err = q.Auth(ctx, logged, showQR)
			} else {
				err = auth.NewFlow(a, auth.SendCodeOptions{}).Run(ctx, client.Auth())
			}
			if err != nil {
				return safeError("auth_login", err)
			}
			status, err = client.Auth().Status(ctx)
			if err != nil || !status.Authorized {
				return "Login verification failed"
			}
		}
		if expected := setting("EXPECTED_USERNAME", s.account); expected != "" && (status.User.Username == "" || !strings.EqualFold(status.User.Username, strings.TrimPrefix(expected, "@"))) {
			return "Telegram username mismatch"
		}
		if login {
			fmt.Fprintln(os.Stderr, "Telegram login verified.")
			return ""
		}
		a := &account{transfers: tickets, events: log, userID: status.User.ID, client: client, api: client.API(), label: s.account, self: client.Self, peers: peers.Options{}.Build(client.API()), policy: p, files: files}
		if incoming != nil {
			go func() {
				for {
					select {
					case <-client.Done():
						return
					case u := <-incoming:
						if _, lost := u.(*tg.UpdatesTooLong); lost {
							log.reset()
							continue
						}
						a.recordUpdates(ctx, u)
					}
				}
			}()
		}
		accounts = append(accounts, a)
		go warm(ctx, client, a.peers)
	}
	if len(accounts) == 0 {
		return "No authorized accounts"
	}
	if err := serve(ctx, server(accounts, selected, timeout), *transport, *host, *port, token, tickets); err != nil && ctx.Err() == nil {
		return safeError("server", err)
	}
	return ""
}

func warm(ctx context.Context, c *telegram.Client, m *peers.Manager) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	dialogs, err := c.API().MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{Limit: 100, OffsetPeer: &tg.InputPeerEmpty{}})
	if err == nil {
		if d, ok := dialogs.AsModified(); ok {
			err = m.Apply(ctx, d.GetUsers(), d.GetChats())
		}
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, code("chat_cache"))
	}
}
