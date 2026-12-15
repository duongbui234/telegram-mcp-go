package main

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

// The client sees stdio. Only the HTTP service opens the Telegram session.
func bridge(ctx context.Context, token string) error {
	return relay(ctx, &mcp.StdioTransport{}, endpoint, token)
}

func relay(ctx context.Context, local mcp.Transport, url, token string) error {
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
