# 4. One module owns local file access

- Status: accepted
- Date: 2026-12-15

## Context

Root checks, extension filters, atomic writes, download directory creation, upload directories and grant-file validation were split across `roots.go`, `media.go`, `transfer.go` and `manage.go`. Some of these opened `os.OpenRoot(roots[0])` directly.

## Decision

`internal/files` owns every local path decision:
- `Policy` is built once from `config.Files`.
- `Scope` gives the roots of one call, with `Open`, `Write`, `Download` and `Reserve`/`Receive` for uploads.
- `ReadGrant` and `ReadPrivate` read owner-only small files.
- `CreatePrivate` writes new owner-only files.

Handlers do not open root directories themselves.

## Consequences

- Symlink, traversal, extension and overwrite rules live in one place, and that is the place they are tested.
- `http.env` and grant files share the same owner-only read.
