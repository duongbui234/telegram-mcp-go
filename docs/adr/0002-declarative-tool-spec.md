# 2. Tools declare their behaviour; cross-cutting code never compares names

- Status: accepted
- Date: 2026-12-15

## Context

The request pipeline, schema builder, validator, account fan-out and HTTP handler each had their own `switch` on tool names. Together they decided which argument holds the chat, whether a tool writes, which tools are forum-scoped, local-only or need an explicit account, and the per-tool limits. Adding or changing a tool meant finding every list.

## Decision

Each catalog entry is built with `spec(name, description, read, destructive, required, optional, handler, options...)`. The options cover the following:
- the chat argument: `on`, `onUsername`, `resolving`;
- the access: `as(gate.Write | gate.Status)`, `ungated`;
- account handling: `localOnly`, `explicit`, `roster`;
- events: `needsEvents`;
- limits: `maxLimit`, `maxPageSize`, `maxSeconds`, `manyIDs`;
- schema shape: `batch`, `textIDs`, `schemaFrom`.

`request.execute`, `validate`, `schema`, `tool.call` and `server` read only these fields.

Handlers keep their existing grouping. A handler shared by related tools may still branch on the tool name for small variants. This decision does not split the 15 grouped handlers into one function per tool. That split can happen file by file later, with no change to the pipeline.

## Consequences

- Everything a tool needs is on its catalog line.
- A new limit or access rule becomes a new option, not another name list.
