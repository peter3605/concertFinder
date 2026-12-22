#!/usr/bin/env python3
"""Summarise `go test -json` output for scripts/test.sh.

Prints the output of failing tests and packages only, then one count line, and exits 1 unless
tests ran and all passed. Two results that look like passes are failures here:

- a database-backed test that skipped because TEST_DATABASE_URL did not reach it (the same
  marker deploy.yml asserts on);
- a run in which no test ran, which is what a mistyped -run pattern gives.
"""
import collections
import json
import sys

MARKER = "TEST_DATABASE_URL not set"
MAX_LINES = 150


def main(path):
    output = collections.defaultdict(list)
    result = {}
    stray = []
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            try:
                ev = json.loads(line)
            except ValueError:
                ev = None
            if not isinstance(ev, dict):  # a toolchain error is printed as plain text
                if line.strip():
                    stray.append(line)
                continue
            key = (ev.get("Package") or ev.get("ImportPath") or "", ev.get("Test") or "")
            action = ev.get("Action")
            if action in ("output", "build-output"):
                output[key].append(ev.get("Output", ""))
            elif action in ("pass", "fail", "skip", "build-fail"):
                result[key] = action

    tests = {k: v for k, v in result.items() if k[1]}
    failed = [k for k, v in result.items() if v in ("fail", "build-fail")]
    passed = sum(v == "pass" for v in tests.values())
    skipped = sum(v == "skip" for v in tests.values())
    no_db = sorted({"%s %s" % k for k, lines in output.items() if any(MARKER in o for o in lines)})

    shown = [s.rstrip("\n") for s in stray] if (failed or not tests) else []
    # A failing package repeats "FAIL"; show its own output only when no test in it explains it.
    explained = {p for p, t in failed if t}
    for pkg, test in sorted(failed):
        if not test and pkg in explained:
            continue
        shown.append("-- %s %s" % (pkg, test))
        shown += [s.rstrip("\n") for s in output[(pkg, test)]
                  if not s.startswith(("=== RUN", "=== PAUSE", "=== CONT"))]
    if shown:
        print("\n".join(shown[:MAX_LINES]))
        if len(shown) > MAX_LINES:
            print("... %d more lines in %s" % (len(shown) - MAX_LINES, path))

    print("   %d tests passed, %d failed, %d skipped"
          % (passed, sum(v == "fail" for v in tests.values()), skipped))
    if no_db:
        print("database-backed tests were skipped, so they prove nothing:\n  " + "\n  ".join(no_db))
    if not passed and not failed:
        print("no test ran: check the package and the -run pattern")
    return 1 if (failed or no_db or not passed) else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
