# work/

The working state of the agent loop. Everything here is written by the agents so that a run can
stop, compact or restart without losing its place. This repository is public, and so is this folder.

| File | Purpose |
|---|---|
| `PLAN.md` | The stories for the current milestone, in order, with status |
| `stories.md` | A snapshot of those stories from Launch Control (the board wins if they differ) |
| `STATE.md` | What the orchestrator has done, is doing and will do next |
| `BLOCKED.md` | Blocked tasks, and questions and approvals that need Peter |
| `BOARD.md` | Board updates the orchestrator could not make itself (only if Notion was unavailable) |
| `tasks/CF-BNN.md` | The brief an implementer works from |
| `reports/CF-BNN-impl.md`, `-test.md`, `-review.md` | What each agent did and found |
| `loop-settings.json` | The loop's permissions, installed by `scripts/loop-setup.sh` |

## The agents

| Agent | Model | Does |
|---|---|---|
| orchestrator | Opus | plans, decides, writes specs and briefs, commits, pushes `loop/post-launch`, updates Launch Control |
| implementer | Sonnet | builds one brief |
| tester | Opus | verifies one story against its brief, adds missing tests |
| reviewer | Opus | reviews one story against the design, conventions and invariants |

Auto-compact is set to 400k tokens. Tests run against the loop's own Postgres container
(`concertfinder-loop-db`, port 5439) with every app setting and key unset.

## Setting up, once

```
cd ~/Repos/concertFinder
git worktree add ../concertFinder-loop loop/post-launch
cd ../concertFinder-loop
scripts/loop-setup.sh
```

Docker Desktop must be running, and `gh` signed in. The script installs the loop's settings and runs
the whole suite once, so a problem with the machine shows up before a run does.

## Starting a run

```
cd ~/Repos/concertFinder-loop
claude --agent orchestrator
```

Then type:

```
Run milestone post-launch.
```

The first time, Claude Code asks you to trust the folder. The orchestrator's instructions hold the
whole procedure, so the prompt can stay short.

## Resuming

Start the same way and type `Continue milestone post-launch.` The orchestrator reads `STATE.md` and
`PLAN.md` and picks up from there.

## After a run

1. Read the summary at the top of `STATE.md`.
2. Work through "Needs Peter" in `BLOCKED.md`; answer in place.
3. Review the draft PR. Merging to `main` deploys, so merge it in the pieces `PLAN.md` names:

   ```
   git push origin <last commit of the piece>:refs/heads/merge/post-launch-1
   gh pr create --base main --head merge/post-launch-1 --title "Post-launch, part 1" --body ""
   ```

   Merge each with a **merge commit, not a squash**: after a squash, the rest of the loop's branch
   conflicts with its own earlier work.
4. After each deploy, work through `docs/checklists/after-merge.md`.
5. Run `/lc:reconcile` (or apply `BOARD.md`) so the board matches what merged.

## Using the repo without the loop

Plain `claude` starts a normal session. The loop only runs with `--agent orchestrator`. Your own work
stays in `~/Repos/concertFinder`, on its own branch. While a run is going, don't `/lc:start` a story
that is in `PLAN.md`.
