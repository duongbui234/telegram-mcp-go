package main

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

func allowed(value, configured string, origin bool) bool {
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

func guard(next http.Handler, hosts, origins, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if !allowed(r.Host, hosts, false) || len(r.Header.Values("Origin")) > 1 || origin != "" && !allowed(origin, origins, true) {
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

func serve(ctx context.Context, s *mcp.Server, transport, host, port, token string, tickets *transfers) error {
	if transport == "stdio" {
		return s.Run(ctx, &mcp.StdioTransport{})
	}
	get := func(*http.Request) *mcp.Server { return s }
	mux := http.NewServeMux()
	if transport == "http" {
		mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(get, &mcp.StreamableHTTPOptions{Stateless: true}))
	} else {
		mux.Handle("/sse", mcp.NewSSEHandler(get, nil))
	}
	handler := guard(mux, env("MCP_ALLOWED_HOSTS", ""), env("MCP_ALLOWED_ORIGINS", ""), token)
	if tickets != nil {
		handler = guard(tickets.routes(handler), env("MCP_ALLOWED_HOSTS", ""), env("MCP_ALLOWED_ORIGINS", ""), "")
	}
	srv := &http.Server{Addr: net.JoinHostPort(host, port), Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	err := srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
