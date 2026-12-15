// Package console talks to the private terminal during setup and login.
package console

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/gotd/td/telegram/auth/qrlogin"
	"golang.org/x/term"
	"rsc.io/qr"
)

// Private reports whether stdin and stderr are both a terminal.
func Private() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd()))
}

// Prompt reads a secret without echo.
func Prompt(title string) (string, error) {
	fmt.Fprint(os.Stderr, title)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	defer clear(b)
	return string(b), err
}

// ShowQR draws a login token as a QR code on stderr.
func ShowQR(_ context.Context, token qrlogin.Token) error {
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
