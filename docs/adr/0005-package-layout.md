# 5. Package layout: thin main, internal modules, one app package

- Status: accepted
- Date: 2026-12-15

## Context

The program was one flat `package main` of about 10,000 lines. Transport and media transfer depended on each other.

## Decision

- `main.go` stays at the repository root, so `go install github.com/duongbui234/telegram-mcp-go@latest` and `go build .` keep working. It only parses the command line.
- `internal/config`, `gate`, `files`, `transport`, `setup`, `proxy`, `state`, `console` and `fail` are separate packages with small interfaces.
- `internal/app` keeps accounts, the catalog, the handlers and the lifecycle (`Serve`, `Login`). The handlers share `request`. Splitting them into `tools/*` packages would mean exporting the request internals for no gain in depth.
- `transport.Serve` takes an optional `Wrap` handler, so transfer routes plug in without transport importing app. That removes the cycle.

## Consequences

- Each extracted package has its own tests, which run in parallel.
- Moving handlers out of `internal/app` is possible later, if a handler group gains a real second caller.
