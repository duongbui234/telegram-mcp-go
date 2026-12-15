package transport

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ErrUnauthorized reports that the HTTP service rejected the token used by Check.
var ErrUnauthorized = errors.New("HTTP 401: the service rejected the bearer token")

type bearer struct {
	token       string
	checkStatus bool
}

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && b.checkStatus && resp.StatusCode == http.StatusUnauthorized {
		resp.Body.Close()
		return nil, ErrUnauthorized
	}
	return resp, err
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
	in, err := local.Connect(ctx)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := localHTTP(url, bearer{token: token}).Connect(ctx)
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

func localHTTP(url string, auth bearer) *mcp.StreamableClientTransport {
	return &mcp.StreamableClientTransport{Endpoint: url, DisableStandaloneSSE: true, HTTPClient: &http.Client{
		Transport:     auth,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Check connects to the shared service and checks that it advertises tools.
func Check(ctx context.Context, url, token string) (int, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "telegram-mcp-go setup"}, nil)
	session, err := client.Connect(ctx, localHTTP(url, bearer{token: token, checkStatus: true}), nil)
	if err != nil {
		return 0, err
	}
	defer session.Close()
	info := session.InitializeResult().ServerInfo
	if info == nil || info.Name != "telegram-mcp-go" {
		return 0, errors.New("unexpected MCP server")
	}
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		return 0, err
	}
	return len(result.Tools), nil
}
