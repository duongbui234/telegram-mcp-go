package main

import (
	"context"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type filePolicy struct {
	roots                []string
	serverOnly, fallback bool
	timeout              time.Duration
	extensions           map[string][]string
	download             string
}

func splitRoots(raw string) []string {
	var roots []string
	start := 0
	for i, r := range raw {
		if r == ':' && i == start+1 && i+1 < len(raw) && strings.ContainsAny(raw[i+1:i+2], "/\\") {
			continue
		}
		if r == ',' || r == ';' || r == ':' {
			roots = append(roots, strings.TrimSpace(raw[start:i]))
			start = i + 1
		}
	}
	if raw != "" {
		roots = append(roots, strings.TrimSpace(raw[start:]))
	}
	return roots
}

func fileConfig(cli []string) (filePolicy, error) {
	p := filePolicy{extensions: map[string][]string{}, download: env("TELEGRAM_DOWNLOAD_SUBDIR", "downloads")}
	var err error
	if p.timeout, err = seconds("TELEGRAM_ROOTS_TIMEOUT_SECONDS", 5); err != nil {
		return p, err
	}
	if p.serverOnly, err = boolean("TELEGRAM_SERVER_ROOTS_ONLY"); err != nil {
		return p, err
	}
	if p.fallback, err = boolean("TELEGRAM_ALLOW_SERVER_ROOTS_FALLBACK"); err != nil {
		return p, err
	}
	if !filepath.IsLocal(p.download) || badPath(p.download) {
		return p, denied
	}
	for _, r := range append(cli, splitRoots(os.Getenv("TELEGRAM_ALLOWED_ROOTS"))...) {
		if r == "" {
			return p, denied
		}
		path, err := filepath.Abs(r)
		if err != nil {
			return p, err
		}
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return p, err
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return p, denied
		}
		config, err := os.UserConfigDir()
		if err != nil {
			return p, err
		}
		private := filepath.Join(config, "telegram-mcp-go")
		if resolved, e := filepath.EvalSymlinks(private); e == nil {
			private = resolved
		}
		if within(path, private) || within(private, path) {
			return p, denied
		}
		p.roots = append(p.roots, path)
	}
	if raw := os.Getenv("TELEGRAM_FILE_EXTENSIONS"); raw != "" {
		for _, rule := range strings.Split(raw, ";") {
			name, list, ok := strings.Cut(rule, ":")
			if !ok || name == "" {
				return p, denied
			}
			for _, ext := range strings.Split(strings.ToLower(list), ",") {
				ext = strings.TrimSpace(ext)
				if !strings.HasPrefix(ext, ".") || len(ext) < 2 {
					return p, denied
				}
				p.extensions[name] = append(p.extensions[name], ext)
			}
		}
	}
	return p, nil
}

func (p filePolicy) effective(ctx context.Context, s *mcp.ServerSession) []string {
	if p.serverOnly || s == nil {
		return p.roots
	}
	if p.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.timeout)
		defer cancel()
	}
	result, err := s.ListRoots(ctx, &mcp.ListRootsParams{})
	if err != nil || len(result.Roots) == 0 {
		if p.fallback {
			return p.roots
		}
		return nil
	}
	var roots []string
	for _, r := range result.Roots {
		u, err := url.Parse(r.URI)
		if err != nil || u.Scheme != "file" || u.Host != "" && u.Host != "localhost" {
			continue
		}
		path := u.Path
		if runtime.GOOS == "windows" {
			path = strings.TrimPrefix(path, "/")
		}
		if !filepath.IsAbs(path) {
			continue
		}
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		for _, base := range p.roots {
			if within(base, path) {
				roots = append(roots, path)
			} else if within(path, base) {
				roots = append(roots, base)
			}
		}
	}
	return roots
}

func within(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && filepath.IsLocal(rel)
}

func badPath(s string) bool {
	return strings.ContainsAny(s, "*?[]{}$|<>\x00") || slices.Contains(strings.Split(strings.ReplaceAll(s, "\\", "/"), "/"), "..")
}

func (p filePolicy) locate(roots []string, tool, path string) (*os.Root, string, error) {
	if len(roots) == 0 || path == "" || badPath(path) {
		return nil, "", denied
	}
	if exts := p.extensions[tool]; len(exts) > 0 && !slices.Contains(exts, strings.ToLower(filepath.Ext(path))) {
		return nil, "", denied
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(roots[0], path)
	}
	for _, base := range roots {
		if !within(base, path) {
			continue
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return nil, "", err
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return nil, "", err
		}
		return root, rel, nil
	}
	return nil, "", denied
}

// Keep the directory boundary enforced during open, including symlink swaps.
func (p filePolicy) open(roots []string, tool, path string, create bool, maxBytes int64) (*os.File, error) {
	root, rel, err := p.locate(roots, tool, path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if create {
		return root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	}
	st, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, denied
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(st, info) || maxBytes > 0 && info.Size() > maxBytes {
		f.Close()
		return nil, denied
	}
	return f, nil
}

// Publish only complete files. Link refuses to replace a concurrent download.
func (p filePolicy) write(roots []string, tool, path string, replace bool, fill func(io.Writer) error) (string, error) {
	root, rel, err := p.locate(roots, tool, path)
	if err != nil {
		return "", err
	}
	defer root.Close()
	tmp := rel + "." + strconv.FormatInt(randomID(), 16) + ".part"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer root.Remove(tmp)
	err = fill(f)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if replace {
		err = root.Rename(tmp, rel)
	} else {
		err = root.Link(tmp, rel)
	}
	return filepath.Join(root.Name(), rel), err
}
