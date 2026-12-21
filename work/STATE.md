# State

The orchestrator keeps this file current and rewrites it after every task. After a compaction or a
restart, this file and `PLAN.md` are the source of truth, not the conversation.

## Summary

Run started 2026-12-21 and ended early the same day, when the build governor refused an agent (see
`BLOCKED.md`). CF-B38 is done and pushed. CF-B39 is built and tested but not reviewed or committed.
Nothing is blocked. No merge piece is complete yet; piece 1 ends at CF-B41.

## Now

- Milestone: post-launch
- Branch: `loop/post-launch`, from `main` at 9b6cebd
- Draft PR: #130 (body in `work/pr-body.md`); CI green on the first push
- Current task: CF-B39. Implementer DONE, tester PASS (847 Go tests, `== all checks passed`). Its changes are
  uncommitted in the working tree: `web/`, `internal/http/app_store_link_test.go`.
- Resume at: (1) check the tree still holds those changes; (2) run the reviewer on
  `work/tasks/CF-B39.md`; (3) commit, push, set the story In Review; (4) CF-B40.
- Fix round: 0

## Done this run

- CF-B38a: passed after 2 fix rounds (843 Go tests). In round 2 the implementer's hand-back message said
  it had run the full suite; its report file says it had not. The tester's full run covers that
  tree. Trust report files and the tester's run, not hand-back messages.

- CF-B38b: passed after 1 fix round (the 429 message). CF-B38 complete.

## Decisions and plan changes

- `origin/main` checked 2026-12-21: nothing the loop's branch lacks.
- CF-B38 split into CF-B38a (server and site) and CF-B38b (iOS). Spec: `docs/specs/invite-requests.md`.
- To fold into the next server task (CF-B40): two stale comments, `internal/db/invite_requests_test.go`
  above `TestDeleteUserRemovesOnlyItsOwnInviteRequests` and `migrations/0031_invite_requests.up.sql:9`;
  both should say deletion matches the confirmed `email` identity.
- iOS baseline before the first app task: `== ios checks passed` (104 tests).
- Slow checks: the two full scripts run side by side where a task needs both (`docs/conventions.md`, Tests).
- To fold into CF-B41 (iOS), from CF-B38b's review: an accessibility label "Email address for the invite
  request" on that field in `LoginView.swift`, and the dead `case 429` in `InviteRequestModel.swift`.
- CF-B40 may go ahead: on 2026-12-21 songkick.com/api_key_requests/new said "we are unable to process new
  applications for API keys". Still needed for its brief: a map of every Songkick use and of each test
  that mentions it (the refused `Explore`). The files to start from: `internal/fallback/songkick*.go`,
  `internal/fallback/fallback.go`, `internal/rate/ledger.go`, `internal/concerts/fallback_state.go`,
  `internal/concerts/search.go`, `internal/config/config.go`, `cmd/server/main.go`.
- One agent at a time, `Explore` included: a second one beside the tester is what met the governor's limit.
