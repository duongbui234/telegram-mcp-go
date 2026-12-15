# 3. One gate decides which chats a tool may open or show

- Status: accepted
- Date: 2026-12-15

## Context

Resolving a target and applying the allow, block, topic and read-status lists used to be spread out:
- the request pipeline;
- about ten secondary `resolve` calls;
- 17 `visible` checks;
- direct reads of `policy.allow` and `policy.block` in the contacts, groups, folders, events and communities code.

A security rule changed in one place could be missed in another.

## Decision

`internal/gate` owns resolution (marked ID, `@username`, alias, `me`) and the policy. Its interface is:
- `Open(target, topic, access)` for the tool's chat;
- `Peer(target)` for secondary chats;
- `Visible` and `VisibleID` for results already in hand;
- `Blocked` for member lists, where only the blocklist applies;
- `Allowlisted` and `Filtering` for actions that reach chats not yet known.

Handlers never see the policy sets.

## Consequences

- The policy rules are tested in one package, without Telegram.
- Event recording, history, folders and communities all filter through the same checks.
