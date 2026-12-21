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

## Blocked tasks
