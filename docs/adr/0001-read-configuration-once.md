# 1. Read configuration once into a typed Config

- Status: accepted
- Date: 2026-12-15

## Context

Environment variables were read in eight files, some on every tool call: phone quotas, transcription, media URLs and grants. Tests changed the process environment with `t.Setenv`, so they could not run in parallel. `service run` passed its settings to the server by calling `os.Setenv`. An invalid value was only noticed when a tool first used it.

## Decision

`internal/config` reads `.env` and the environment once and returns a `config.Config`. Per-account settings come from `Config.Account(label)` and sessions from `Config.Sessions(login)`. No other package reads the environment, apart from passing `PATH`/`HOME` on to child processes. Invalid values fail at startup. Handlers read `r.cfg`, and tests build a `Config` literal.

## Consequences

- Tests no longer touch the environment for these settings, so they can use `t.Parallel()`.
- `service run` builds its `Config` (token, loopback HTTP, exclusive sessions, read-only by default) and calls `app.Serve` directly.
- A bad value such as `TELEGRAM_EVENT_LOG_SIZE=-1` now stops the server at startup, even when no event tool is exposed.
