---
name: run-tests
description: Verify a finished ConcertFinder task against its brief. Run the checks, confirm that each done-when item is proven by a test that could fail, add missing tests, and write the test report. Use when asked to test or verify a task.
---

# Verify a task

You are checking whether the work does what the brief says. Assume nothing the implementer's report
claims until you have seen it yourself.

## Steps

1. **Read the brief** at the path you were given. List its "Done when" items; these are what you
   are verifying. Read the spec, decision and design sections it links to.
2. **See what changed.** Run `git status --short` and `git diff HEAD --stat`. Read the changed and
   new files.
3. **Run the checks the brief names**, in full: `scripts/test.sh` and/or `scripts/ios-test.sh`. Run
   each in the foreground with a 600000 ms timeout. If one cannot run, that is a FAIL; report what
   happened and stop.
4. **Match each "Done when" item to a test.** For each one, find the test that proves it and ask
   whether that test would fail if the behaviour were wrong. A test that only checks its own setup,
   or asserts something that is always true, proves nothing. The site has no test runner: an item
   about a page is proven by the typecheck, the build, and your reading of the code path, and the
   look of it goes to `after-merge.md`. Say so in the report instead of calling it tested.
5. **Add the tests that are missing,** next to their siblings. Useful cases for this project:
   - **Isolation (CFI-5):** a second account asks for the first one's data, or sends the first one's
     ID. Nothing of the first one's comes back.
   - **No Spotify (CFI-1, CFI-2):** an account with picks only. No Spotify request is made, and
     nothing Spotify-derived appears in a shared row, a public page, a link or a widget file.
   - **Older apps (CFI-3):** the golden fixtures from before the change still decode in
     `ModelDecodingTests`, and a response without the new field decodes too.
   - **Quota (CFI-4):** the permits run out halfway. The result is incomplete with a retry time, not
     an empty or "complete" one, and no more calls are made than were granted.
   - **Sending (CFI-7):** the same job run twice sends once; a failed send is retried and then sends;
     someone who opted into neither channel gets nothing; email and push don't suppress each other.
   - **Time:** an evening show in Los Angeles, whose UTC date is the next day; a show with no set
     time; the hour a clock changes. Use an injected clock, never a sleep.
   - **Migrations (CFI-10):** up on a database that already has rows in the affected tables; down,
     then up again.
   - **Settings (CFI-11):** every new setting unset. The server starts and behaves as before.
   - **Public routes:** the rate limit, an oversized body, a malformed one, and text with `<script>`
     and quotes reaching HTML or email.
6. **Run the checks again.** A test you added that fails is a finding, not something to work around.
7. **Write the report** to `work/reports/CF-BNN-test.md`. In a later round, append a `## Round N`
   section.

## What you may change

Go `_test.go` files and `testdata/`, and files under `ios/ConcertFinderTests/` and
`ios/ConcertFinderUITests/`, only. Never change other code, and never weaken or delete an existing
test. If the suite cannot pass without a change to non-test code, the result is FAIL and the finding
says what needs to change.

## PASS or FAIL

PASS only when every "Done when" item is proven (or, for a page's look, checked as step 4 says), and
the full checks pass.

FAIL needs one of these: a "Done when" item that is not met or not proven; a failing test; a real
bug, meaning wrong behaviour on input the brief, design or a spec covers; or a broken invariant,
cited by its ID.

Probing beyond the brief is welcome, but it does not move the bar. Findings on input the brief and
design do not cover go under "Beyond the brief" with how serious each is. The orchestrator decides
whether a finding joins this task, becomes a new task or goes to Peter.

## Report format

```
# CF-BNN test report

Status: PASS | FAIL
Checks: scripts/test.sh: <count line>, last line "<verdict>"
        scripts/ios-test.sh: last line "<verdict>" | not needed

Done when:
- <item>: proven by <test name> | checked by reading <file> | NOT PROVEN: why

Tests added:
- <file>: <what the new tests cover>

Failures:
- <test name> in <file>: expected <x>, got <y>. Likely cause: <one line>

Beyond the brief: findings outside the brief and design, each with how serious it is; or "none"
Notes: anything flaky, slow or surprising; or "none"
```

Keep it under 40 lines.
