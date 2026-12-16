#!/usr/bin/env bash
# One-time setup of the agent loop's worktree (work/README.md). Run it from that worktree, after
# `git worktree add ../concertFinder-loop loop/post-launch`. Safe to run again.
#
# It installs the loop's permission settings, checks the tools, and runs the whole suite once on
# the untouched tree, so a problem with this machine is never mistaken for a problem with a task.
set -euo pipefail
cd "$(dirname "$0")/.."

branch="$(git branch --show-current)"
if [ "$branch" != loop/post-launch ]; then
  echo "This is branch '${branch}', not loop/post-launch. Run it from the loop's worktree:" >&2
  echo "  git worktree add ../concertFinder-loop loop/post-launch" >&2
  echo "  cd ../concertFinder-loop && scripts/loop-setup.sh" >&2
  exit 1
fi
if [ -d .git ]; then
  echo "This is the main checkout, not a separate worktree. The loop needs its own:" >&2
  echo "  git switch main && git worktree add ../concertFinder-loop loop/post-launch" >&2
  exit 1
fi

missing=""
for tool in go node npm docker gh xcodegen xcodebuild python3; do
  command -v "$tool" >/dev/null || missing="$missing $tool"
done
if [ -n "$missing" ]; then echo "Install these first:$missing" >&2; exit 1; fi
docker info >/dev/null 2>&1 || { echo "Start Docker Desktop, then run this again." >&2; exit 1; }
gh auth status >/dev/null 2>&1 || { echo "Run 'gh auth login' first: the loop opens the draft PR." >&2; exit 1; }

# Kept untracked, so these denials never reach main or a normal session.
if [ -f .claude/settings.local.json ] && ! cmp -s work/loop-settings.json .claude/settings.local.json; then
  cp .claude/settings.local.json .claude/settings.local.json.bak
  echo "Kept your existing .claude/settings.local.json as .claude/settings.local.json.bak"
fi
cp work/loop-settings.json .claude/settings.local.json
echo "Installed the loop's settings in .claude/settings.local.json"

echo "Running the whole suite once (a few minutes the first time)..."
scripts/test.sh

cat <<'DONE'

Ready. Start the loop from this folder:

  claude --agent orchestrator

and type:  Run milestone post-launch.
DONE
