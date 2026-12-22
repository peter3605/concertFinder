---
name: write-task-brief
description: Write a ConcertFinder task brief in work/tasks/ that an implementer with no other context can build from. Use before handing any story to the implementer.
---

# Write a task brief

The implementer starts with nothing but the brief, `CLAUDE.md` and the files the brief points to.
The tester and reviewer judge the work against the same brief. Write it for all three.

## Before you write

- You have read the story in `work/stories.md` and its live page on the board.
- Any contract the task needs (table, route, JSON field, job, setting, page or screen flow) exists
  in `docs/specs/`, and any decision it needs is in `docs/decisions/`.
- Any third-party field the task reads has been confirmed in that API's documentation, and the spec
  quotes the field path.
- The task is one reviewable change: a few packages or screens, and a diff a reviewer can read in
  one sitting. If the story is bigger, split it in `work/PLAN.md` first (`CF-BNNa`, `CF-BNNb`),
  server before clients.
- Each "Done when" item is either provable now by a named test or command, or moved to
  `docs/checklists/after-merge.md` because only production or a real device can show it.

## Template

Save as `work/tasks/CF-BNN.md`.

```
# CF-BNN: <story title, or the part this task covers>

Story: <Launch Control URL>
Depends on: <task IDs, or none>
Checks: scripts/test.sh | scripts/ios-test.sh | both

## Goal
One or two sentences: what exists after this task that did not before, and why it matters.

## Context to read
- `CLAUDE.md`, "<the constraint's opening words>": why it applies
- `docs/design.md` §<n>, or `docs/public-path.md` §<n>: why it is relevant
- `docs/specs/<file>.md`, section <name>: why it is relevant
- `docs/decisions/<file>.md`: why it is relevant
- `<path to existing code>`: the pattern to follow there

## What to build
The behaviour, the packages, tables, routes, pages and screens involved, and where they go in the
layout from `docs/conventions.md`. Say what, not how, unless a decision fixes the how. Name every new
setting with its default, and what unset means. Give user-facing copy where the wording matters.

## Out of scope
What a reasonable implementer might add that you do not want in this task.

## Done when
- [ ] <observable behaviour>, checked by <test or command>
- [ ] Docs updated: <file and section>
- [ ] <the full check scripts named above> pass

## After merge (Peter)
Items moved to `docs/checklists/after-merge.md`, or "none".

## Tests this task may change or remove
none | each existing test whose behaviour this brief changes, and why.

## Invariants
Which invariants in `docs/invariants.md` this task touches, by ID, and what each means here; or
"none".
```

## Rules

- Link to `CLAUDE.md`, design, spec and story text; do not copy long passages. Two copies drift.
- "Done when" items describe behaviour, not effort. "A second request for the same address answers
  202 and leaves one row, covered by a test" can be checked. "Duplicates are handled" cannot.
- Name the edge cases you care about. For ConcertFinder they are usually: an account with no
  Spotify; a Spotify account; someone else's data; an older iOS build that has never heard of the
  new field; a scan that ran out of quota or failed halfway; the same job run twice; a show with no
  set time; the venue's time zone against UTC; a bill with several of the person's artists; text
  from an API or a person reaching HTML, email or a push.
- Any task that adds or changes a route names who may call it (public, signed-in, admin), its rate
  limiter, and what it answers without a valid session.
- Any task that sends something says which opt-in it respects, which channel it records in the sent
  ledger, and what stops a second send.
- Any task that calls Ticketmaster says how many calls it costs, per person per day, and where they
  are charged.
- Do not change a brief after the implementer has started, except to answer a BLOCKED question.
  Note the change at the bottom under `## Changes`.
