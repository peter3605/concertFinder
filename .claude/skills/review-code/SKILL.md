---
name: review-code
description: Review the change for a finished ConcertFinder task against its brief, the design, the conventions and the invariants, then write the review report with a PASS or CHANGES verdict. Use when asked to review a task.
---

# Review a task

The tester has shown the code does what the brief says. You are checking what tests do not: that it
is the right change, that it keeps the invariants, that it is safe to deploy to the live site, and
that it will be easy to build on.

## Steps

1. **Read the brief**, then `work/reports/CF-BNN-impl.md` and `work/reports/CF-BNN-test.md`.
2. **Read the change.** Run `git status --short` to find new files and `git diff HEAD` for changed
   ones. Read every changed and new file in full, not only the diff lines.
3. **Read what it is judged against:** the constraints in `CLAUDE.md` for the code it touches, the
   design, spec and decision files the brief links to, `docs/conventions.md` and
   `docs/invariants.md`.
4. **Go through the checklist** below and write down each finding with its severity.
5. **Write the report** to `work/reports/CF-BNN-review.md`. In a later round, append a `## Round N`
   section and say which earlier findings are now fixed.

## Checklist

**Scope**
- Does the change do what the brief asks, all of it, and nothing listed under "Out of scope"?
- Are there deviations the implementer did not report?

**Invariants**
- Check each invariant the brief names, and any other the change touches, by ID.
- CFI-1, CFI-2: can anything derived from Spotify reach `concerts.data`, a public page, a shared
  link, the widget's file, a log, or a person who did not sign in with Spotify?
- CFI-3: is every API change additive, for builds already on phones? Does an older build cope with
  the new value, not only the new field?
- CFI-4: is every Ticketmaster call charged? Does running out look like "wait", not "no shows"?
- CFI-5: every query that reads a person's data filters by `user_id`, and IDs from the request are
  checked, not trusted. Nothing about admins in `/api/me/*`, `/api/auth/me` or `/api/site-info`.
- CFI-6: secrets, tokens, invite codes or people's email addresses in logs, errors or fixtures.
- CFI-7: which opt-in does each send respect? Is the ledger written after the send, for the right
  channel? Would turning a setting on announce a backlog?
- CFI-8: does anything new enter `DedupKey` or `EventKey`, or compute a show's day from UTC?
- CFI-10: is the migration safe on a live table (additive, no long lock, rows stay valid, works
  under the previous release's code while the new one rolls out)? Does its down file work?
- CFI-11: with every new setting unset, does the server start, `render-env.sh` render, and
  everything behave as before?

**Web and iOS**
- React's escaping left on; server-rendered HTML through `html/template`. No open redirect.
- Errors are shown, and "failed" is not shown as "empty". A failed optimistic change rolls back.
- iOS: state resets on sign-out (`reset()` on each model); nothing blocks the main actor; VoiceOver
  labels and Dynamic Type as on the screens beside it.
- The site and the app say the same thing about the same feature.

**Correctness**
- Does the code match the design and specs where they are specific? Where they differ, they win.
- Edge cases from the brief, plus: two tabs or two devices at once, a job retried after a crash
  between two steps, a partially failed scan.
- Do errors surface (logged with the user ID and source), or are they swallowed?

**Production fit**
- The API has a 320 MB cap on a shared 2 GB box and a small database pool: no unbounded queries, no
  loading every concert into memory, no N+1 queries on the feed.
- New background work respects river's uniqueness and the five workers everyone shares.
- Anything that needs Peter after merge is in `docs/checklists/after-merge.md`.

**Tests**
- Would the tests fail if the behaviour were wrong?
- Was any test changed or removed that the brief does not list?

**Maintainability**
- Does it follow `docs/conventions.md`, and the comments-say-why style of the code around it?
- Is `CLAUDE.md` still true? A constraint this change altered must be updated with it.
- Is there a simpler way to do the same thing? Is anything built for a need that does not exist yet?

## Severity

- **Blocker:** breaks an invariant, contradicts the design, a spec or the brief, a security hole, or
  a real bug. Any blocker means CHANGES.
- **Should fix:** will cost time later; a convention broken, a missing edge-case test, needless
  complexity. Three or more mean CHANGES.
- **Note:** worth knowing, no action needed. Never a reason for CHANGES.

Do not raise style preferences the conventions do not cover. Do not ask for work the brief put out
of scope; if you think the brief is wrong, say so under "For the orchestrator".

## Report format

```
# CF-BNN review report

Verdict: PASS | CHANGES
Summary: two or three lines on the change and its quality.

Findings:
- [Blocker] <file>:<line>: what is wrong (CFI-N if an invariant). Fix: what to do.
- [Should fix] <file>:<line>: what is wrong. Fix: what to do.
- [Note] <file>:<line>: observation.

Invariants checked: CFI-N, CFI-N ... all hold | which do not
For the orchestrator: none | a problem with the brief, design, spec or plan
```

Keep it under 40 lines.
