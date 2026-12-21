# State

The orchestrator keeps this file current and rewrites it after every task. After a compaction or a
restart, this file and `PLAN.md` are the source of truth, not the conversation.

## Summary

Run started 2026-12-21, in progress.

## Now

- Milestone: post-launch
- Branch: `loop/post-launch`, from `main` at 9b6cebd
- Draft PR: not opened yet
- Current task: CF-B38b (iOS), brief to write
- Fix round: 0

## Done this run

- CF-B38a: passed after 2 fix rounds (843 Go tests). In round 2 the implementer's hand-back message said
  it had run the full suite; its report file says it had not. The tester's full run covers that
  tree. Trust report files and the tester's run, not hand-back messages.

## Decisions and plan changes

- `origin/main` checked 2026-12-21: nothing the loop's branch lacks.
- CF-B38 split into CF-B38a (server and site) and CF-B38b (iOS). Spec: `docs/specs/invite-requests.md`.
- To fold into the next server task (CF-B40): two stale comments, `internal/db/invite_requests_test.go`
  above `TestDeleteUserRemovesOnlyItsOwnInviteRequests` and `migrations/0031_invite_requests.up.sql:9`;
  both should say deletion matches the confirmed `email` identity.
