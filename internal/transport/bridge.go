package transport

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearer string

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// Bridge relays stdio to the HTTP service at url. The client sees stdio;
// only the HTTP service opens the Telegram session.
func Bridge(ctx context.Context, url, token string) error {
	return Relay(ctx, &mcp.StdioTransport{}, url, token)
}

// Relay copies MCP messages between local and the HTTP service at url.
func Relay(ctx context.Context, local mcp.Transport, url, token string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	remote := &mcp.StreamableClientTransport{Endpoint: url, DisableStandaloneSSE: true, HTTPClient: &http.Client{
		Transport:     bearer(token),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	in, err := local.Connect(ctx)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := remote.Connect(ctx)
	if err != nil {
		return err
	}
	defer out.Close()
	done := make(chan error, 2)
	forward := func(src, dst mcp.Connection) {
		for {
			msg, err := src.Read(ctx)
			if err == nil {
				err = dst.Write(ctx, msg)
			}
			if err != nil {
				done <- err
				return
			}
		}
	}
	go forward(in, out)
	go forward(out, in)
	select {
	case <-ctx.Done():
		return nil
	case err := <-done:
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
}
