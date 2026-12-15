// Package files decides which local paths file tools may read or write.
//
// A Policy is built once from configuration. Each tool call asks it for a
// Scope, the directories this MCP session may use (the client's roots narrowed
// to the configured ones). Every open, write, download, upload and grant goes
// through this package, so the directory rules live in one place.
package files

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/duongbui234/telegram-mcp-go/internal/config"
	"github.com/duongbui234/telegram-mcp-go/internal/fail"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	errDenied  = fail.Denied
	errInvalid = fail.Invalid
)

// Policy is the configured set of directories and file rules.
type Policy struct {
	roots                []string
	serverOnly, fallback bool
	timeout              time.Duration
	extensions           map[string][]string
	download             string
}

// New validates the configured roots. private is the directory holding
// secrets; no root may contain it or sit inside it.
func New(cfg config.Files, private string) (*Policy, error) {
	p := &Policy{serverOnly: cfg.ServerOnly, fallback: cfg.Fallback, timeout: cfg.RootsTimeout, extensions: cfg.Extensions, download: cfg.DownloadSubdir}
	if !filepath.IsLocal(p.download) || BadPath(p.download) {
		return nil, errDenied
	}
	if resolved, err := filepath.EvalSymlinks(private); err == nil {
		private = resolved
	}
	for _, r := range cfg.Roots {
		if r == "" {
			return nil, errDenied
		}
		path, err := filepath.Abs(r)
		if err != nil {
			return nil, err
		}
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if err != nil || !info.IsDir() {
			return nil, errDenied
		}
		if private != "" && (within(path, private) || within(private, path)) {
			return nil, errDenied
		}
		p.roots = append(p.roots, path)
	}
	return p, nil
}

// Fixed returns a policy over already-resolved directories, for tests.
func Fixed(roots ...string) *Policy {
	return &Policy{roots: roots, serverOnly: true, download: "downloads"}
}

// Roots returns the configured directories.
func (p *Policy) Roots() []string { return slices.Clone(p.roots) }

// Contains reports whether path lies inside a configured root.
func (p *Policy) Contains(path string) bool {
	for _, root := range p.roots {
		if within(root, path) {
			return true
		}
	}
	return false
}

// Allows reports whether tool may use a file with extension ext.
func (p *Policy) Allows(tool, ext string) bool {
	exts := p.extensions[tool]
	return len(exts) == 0 || slices.Contains(exts, strings.ToLower(ext))
}

// Scope returns the directories one MCP session may use. With client roots
// enabled it asks the client, keeping only directories inside configured roots.
func (p *Policy) Scope(ctx context.Context, s *mcp.ServerSession) Scope {
	return Scope{p, p.effective(ctx, s)}
}

func (p *Policy) effective(ctx context.Context, s *mcp.ServerSession) []string {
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
		if path, err = filepath.EvalSymlinks(path); err != nil {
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

// Scope is the set of directories available to one tool call.
type Scope struct {
	p     *Policy
	roots []string
}

// Empty reports whether no directory is available.
func (s Scope) Empty() bool { return len(s.roots) == 0 }

func (s Scope) locate(tool, path string) (*os.Root, string, error) {
	if len(s.roots) == 0 || path == "" || BadPath(path) || !s.p.Allows(tool, filepath.Ext(path)) {
		return nil, "", errDenied
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.roots[0], path)
	}
	for _, base := range s.roots {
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
	return nil, "", errDenied
}

// Open opens a regular file for reading, refusing files over maxBytes (when
// positive). The directory boundary holds during open, including symlink swaps.
func (s Scope) Open(tool, path string, maxBytes int64) (*os.File, error) {
	root, rel, err := s.locate(tool, path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	st, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errDenied
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(st, info) || maxBytes > 0 && info.Size() > maxBytes {
		f.Close()
		return nil, errDenied
	}
	return f, nil
}

// Write publishes only complete files and returns the absolute path. Without
// replace it refuses to overwrite, including a concurrent download.
func (s Scope) Write(tool, path string, replace bool, fill func(io.Writer) error) (string, error) {
	root, rel, err := s.locate(tool, path)
	if err != nil {
		return "", err
	}
	defer root.Close()
	return publish(root, rel, replace, fill)
}

func publish(root *os.Root, rel string, replace bool, fill func(io.Writer) error) (string, error) {
	var b [8]byte
	rand.Read(b[:])
	tmp := rel + "." + strconv.FormatUint(binary.LittleEndian.Uint64(b[:]), 16) + ".part"
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer root.Remove(tmp)
	err = fill(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if replace {
		err = root.Rename(tmp, rel)
	} else {
		err = root.Link(tmp, rel)
	}
	return filepath.Join(root.Name(), rel), err
}

// Download writes a media file. An empty path picks name inside the download
// subdirectory of the first directory, creating it when missing.
func (s Scope) Download(tool, path, name string, fill func(io.Writer) error) (string, error) {
	if path == "" {
		if len(s.roots) == 0 {
			return "", errDenied
		}
		root, err := os.OpenRoot(s.roots[0])
		if err != nil {
			return "", err
		}
		err = root.MkdirAll(s.p.download, 0700)
		root.Close()
		if err != nil {
			return "", err
		}
		path = filepath.Join(s.p.download, name)
	}
	return s.Write(tool, path, false, fill)
}

// Upload is a reserved, not yet written, file in a fresh uploads directory.
type Upload struct {
	Path string
	dir  string
	s    Scope
}

// Reserve picks uploads/<random>/name inside the first directory.
func (s Scope) Reserve(name string) (Upload, error) {
	name = strings.TrimSpace(name)
	if len(s.roots) == 0 || name == "" || name == "." || filepath.Base(name) != name || BadPath(name) || strings.ContainsAny(name, "/\\:\r\n") {
		return Upload{}, errInvalid
	}
	dir := filepath.Join("uploads", rand.Text())
	return Upload{Path: filepath.Join(s.roots[0], dir, name), dir: dir, s: s}, nil
}

// ErrUploadSetup reports that the upload directory could not be created.
var ErrUploadSetup = errors.New("cannot prepare upload directory")

// Receive creates the upload directory and writes the file once. On failure
// it removes the directory again. A directory failure wraps ErrUploadSetup.
func (u Upload) Receive(tool string, fill func(io.Writer) error) error {
	root, err := os.OpenRoot(u.s.roots[0])
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUploadSetup, err)
	}
	defer root.Close()
	if err = root.MkdirAll(u.dir, 0700); err != nil {
		return fmt.Errorf("%w: %w", ErrUploadSetup, err)
	}
	if _, err = u.s.Write(tool, u.Path, false, fill); err != nil {
		root.Remove(u.dir)
	}
	return err
}

// ReadGrant reads a small private file named by absolute path that sits
// outside every configured root and is not reached through a symlink.
func (p *Policy) ReadGrant(path string, limit int64) ([]byte, os.FileInfo, error) {
	if !filepath.IsAbs(path) {
		return nil, nil, errDenied
	}
	if actual, err := filepath.EvalSymlinks(path); err != nil || actual != path || p.Contains(path) {
		return nil, nil, errDenied
	}
	return ReadPrivate(path, limit)
}

// ReadPrivate reads a regular file of at most limit bytes that only the
// current user can access.
func ReadPrivate(path string, limit int64) ([]byte, os.FileInfo, error) {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, nil, errDenied
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, errDenied
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(st, current) || !privateOwner(f, current) {
		return nil, nil, errDenied
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, nil, errDenied
	}
	return data, st, nil
}

// CreatePrivate writes a new owner-only file and fails if it exists.
func CreatePrivate(path, data string) error {
	f, err := openPrivate(path)
	if err != nil {
		return err
	}
	_, err = f.WriteString(data)
	err = errors.Join(err, f.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}

func within(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && filepath.IsLocal(rel)
}

// Within reports whether path lies inside base.
func Within(base, path string) bool { return within(base, path) }

// BadPath rejects glob characters, shell metacharacters and parent references.
func BadPath(s string) bool {
	return strings.ContainsAny(s, "*?[]{}$|<>\x00") || slices.Contains(strings.Split(strings.ReplaceAll(s, "\\", "/"), "/"), "..")
}
