package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGuard(t *testing.T) {
	t.Parallel()
	g := Guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), "", "", "test")
	for _, tc := range []struct {
		host, origin, auth string
		want               int
	}{
		{"localhost:8765", "", "Bearer test", 204}, {"localhost", "https://wrong.invalid", "Bearer test", 403}, {"other", "", "Bearer test", 403}, {"127.0.0.1", "", "", 401},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+"/mcp", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", tc.auth)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Error(tc, w.Code)
		}
	}
}

func TestBridge(t *testing.T) {
	t.Parallel()
	s := mcp.NewServer(&mcp.Implementation{Name: "telegram-mcp-go", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "hello"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Test User"}}}, nil, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true})
	ts := httptest.NewServer(Guard(handler, "", "", "secret"))
	defer ts.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if count, err := Check(ctx, ts.URL+"/mcp", "secret"); err != nil || count != 1 {
		t.Fatalf("service status: %d tools, %v", count, err)
	}
	if _, err := Check(ctx, ts.URL+"/mcp", "wrong"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("wrong token: %v", err)
	}
	client, local := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- Relay(ctx, local, ts.URL+"/mcp", "secret") }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "bridge-test", Version: "1"}, nil).Connect(ctx, client, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 {
		t.Fatal(err)
	}
	v, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "hello"})
	if err != nil || v.IsError || !strings.Contains(v.Content[0].(*mcp.TextContent).Text, "Test User") {
		t.Fatal(err)
	}
	cs.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("bridge did not exit")
	}
}
