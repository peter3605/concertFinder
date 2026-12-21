# Blocked and needs Peter

The orchestrator adds entries; Peter answers them in place (`Answer (date): ...`). An answered entry
is a decision; the orchestrator does not reopen it.

## Needs Peter

- **2026-12-21, run ended early: the build governor refused an agent.** Its message: "Machine at capacity
  (4/1 build slots held, 2 agents, thermal: fair)", with two other Claude sessions holding slots. The
  refused call was a read-only `Explore` for CF-B40, which the orchestrator had started beside the
  CF-B39 tester. Under `CLAUDE.md` rule 11 the run stops here. No task is blocked. To resume: when the
  other sessions are done, start the orchestrator and type `Continue milestone post-launch.`
  Resolved 2026-12-21: Peter restarted the run.

- **2026-12-21, CF-B42a: allow a third fix round?** One small, known fix is left (below) and the two rounds are
  used. Holding on it: CF-B42b (site), CF-B42c (app) and CF-B44 (on-sale reminders). Recommended: yes.
  Answer:

## Blocked tasks

- **CF-B42a, Alerts for picks: server.** Blocked 2026-12-21 after two fix rounds.
  - **What fails:** when a Ticketmaster lookup hits the client's own 10-second timeout, the scan still counts
    that artist as searched in full, so the next scan announces shows that were already listed. The test is
    `TestTimedOutLookupIsNotCoveredByACompleteScan` (`work/reports/CF-B42a-test.md`, Round 3).
  - **Fix:** in `searchOne`, treat a timeout as the scan's own only when `ctx.Err() != nil`; otherwise record the
    artist as failed. Everything else passed its last test run. The reviewer has not seen round 2.
  - **Not split:** the gap is in the rule every alert depends on, so the rest can't ship without it.
  - **Where the code is:** stash "CF-B42a blocked", `85d4514fe6b033635c31be500caf31f364b6bdfe`. Bring it back with
    `git stash apply <sha>` on a clean tree. The brief's "To resume" section says what to do next.
  - **Migration number:** the stash holds 0033. If another task has used it by then, renumber the stashed one to
    the next free number, or production would skip it.
