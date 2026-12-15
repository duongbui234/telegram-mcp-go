// Package transport serves an MCP server over stdio, Streamable HTTP or SSE,
// guards HTTP requests by host, origin and bearer token, and relays a stdio
// client to the HTTP service.
package transport

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Allowed reports whether value (a Host header or, with origin, an Origin
// header) is in the configured comma-separated list, or loopback when none is set.
func Allowed(value, configured string, origin bool) bool {
	if configured != "" {
		for _, v := range strings.Split(configured, ",") {
			if strings.EqualFold(strings.TrimSpace(v), value) {
				return true
			}
		}
		return false
	}
	if origin {
		u, err := url.Parse(value)
		if err != nil || u.User != nil || u.Path != "" || u.Scheme != "http" && u.Scheme != "https" {
			return false
		}
		value = u.Host
	}
	if h, _, err := net.SplitHostPort(value); err == nil {
		value = h
	}
	return strings.EqualFold(value, "localhost") || value == "127.0.0.1" || value == "::1" || value == "[::1]"
}

// Guard rejects foreign hosts and origins and, when token is set, requests
// without the matching bearer token.
func Guard(next http.Handler, hosts, origins, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !Allowed(r.Host, hosts, false) || len(r.Header.Values("Origin")) > 1 || origin != "" && !Allowed(origin, origins, true) {
			w.WriteHeader(403)
			return
		}
		if token != "" && subtle.ConstantTimeCompare([]byte("Bearer "+token), []byte(r.Header.Get("Authorization"))) != 1 {
			w.WriteHeader(401)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Options says where and how to serve.
type Options struct {
	Transport, Host, Port, Token string
	AllowedHosts, AllowedOrigins string
	// Wrap, when set, routes extra HTTP endpoints in front of MCP. It runs
	// behind the host and origin guard but not the token check.
	Wrap func(mcp http.Handler) http.Handler
}

// Serve runs s until ctx ends.
func Serve(ctx context.Context, s *mcp.Server, o Options) error {
	if o.Transport == "stdio" {
		return s.Run(ctx, &mcp.StdioTransport{})
	}
	get := func(*http.Request) *mcp.Server { return s }
	mux := http.NewServeMux()
	if o.Transport == "http" {
		mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(get, &mcp.StreamableHTTPOptions{Stateless: true}))
	} else {
		mux.Handle("/sse", mcp.NewSSEHandler(get, nil))
	}
	handler := Guard(mux, o.AllowedHosts, o.AllowedOrigins, o.Token)
	if o.Wrap != nil {
		handler = Guard(o.Wrap(handler), o.AllowedHosts, o.AllowedOrigins, "")
	}
	host, port := o.Host, o.Port
	srv := &http.Server{Addr: net.JoinHostPort(host, port), Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	err := srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
