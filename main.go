// Command telegram-mcp-go serves a Telegram account to MCP clients.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/duongbui234/telegram-mcp-go/internal/app"
	"github.com/duongbui234/telegram-mcp-go/internal/config"
	"github.com/duongbui234/telegram-mcp-go/internal/console"
	"github.com/duongbui234/telegram-mcp-go/internal/setup"
	"golang.org/x/term"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	explicitMenu := len(args) > 0 && args[0] == "menu"
	interactive := len(args) == 0 && console.Private() && term.IsTerminal(int(os.Stdout.Fd()))
	if explicitMenu || interactive {
		return setup.Menu(ctx, dir, args)
	}
	if setup.Commands(args) {
		return setup.Manage(ctx, dir, args, os.Getenv)
	}
	if len(args) == 2 && args[0] == "service" && args[1] == "run" {
		cfg, err := setup.ServiceConfig(dir, os.Environ())
		if err != nil {
			return err
		}
		return app.Serve(ctx, cfg)
	}
	// A bad setting must not hide --help, so report it after flag parsing.
	cfg, cfgErr := config.Load(dir, os.Environ())
	if cfgErr != nil && cfg.Dir == "" {
		return cfgErr
	}
	login := len(args) > 0 && args[0] == "login"
	if login {
		args = args[1:]
	}
	fs := flag.NewFlagSet("telegram-mcp-go", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.Transport, "transport", cfg.Transport, "stdio, http or sse")
	fs.StringVar(&cfg.Host, "host", cfg.Host, "HTTP bind address")
	fs.StringVar(&cfg.Port, "port", cfg.Port, "HTTP port")
	label, qr := "default", false
	if login {
		fs.StringVar(&label, "label", label, "account label")
		fs.BoolVar(&qr, "qr", false, "scan a QR code")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(os.Stderr)
			fmt.Fprintln(os.Stderr, setup.Usage)
			fs.PrintDefaults()
			return nil
		}
		return errors.New("Invalid arguments. Use --help or login --help.")
	}
	if cfgErr != nil {
		return cfgErr
	}
	if login {
		if fs.NArg() != 0 {
			return errors.New("Run login in a private terminal with a valid label")
		}
		return app.Login(ctx, cfg, label, qr)
	}
	// Directories on the command line come before TELEGRAM_ALLOWED_ROOTS.
	cfg.Files.Roots = append(fs.Args(), cfg.Files.Roots...)
	return app.Serve(ctx, cfg)
}
