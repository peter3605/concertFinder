# CF-B44b-ci review report

Verdict: PASS
Summary: A small, right-sized fix. `testdb.Isolated` opens `db.DefaultMaxConns` connections whatever the CPU count, the four tests
that run sends at once have a 20s deadline, and a new test pins the production margin. The only production changes are a constant that
moved (still 5) and a comment. Reviewed by reading; I ran no checks and rely on the implementer's and tester's runs.

Findings:
- [Note] internal/db/digest.go:102: "With fewer, every connection can be held by a send here" is stronger than the code. That needs a pool
  no larger than the number of concurrent sends; between that and twice it, sends queue but one can always finish, as `fn` takes one
  connection at a time. The two-per-send rule is still the right margin and is what the brief asked for.
- [Note] cmd/server/main.go:296: the older comment says five workers sending to one user can hold ten. As the tester says, that is six;
  ten is for five different users. The threshold is right. Worth correcting when that block is next edited.
- [Note] cmd/server/main.go:300: the warning is inline and has no test. It predates this task (CF-B47) and only logs.

Checked:
- Scope: every "What to build" item is there. The worker constant and the warning already existed, which the implementer reported.
  No lock behaviour, worker count or pool default changed. The CF-B48b files were ignored.
- Tests: in the three changed test files only the context and the deadline check are new; no assertion was weakened or removed. The
  four-sends test still wants exactly one email. The margin test holds all five sends in flight before any returns, so it really
  overlaps them, and it fails if the test pool's size drifts from `DefaultMaxConns`.
- Other callers: the four `WithSendLock` callers in `internal/jobs` are the digest, instant notify, push and on-sale senders. Each
  test that races them now uses `sendsAtOnce`.
- `CLAUDE.md` is still true: the default of 20 and the five workers are unchanged.

Invariants checked: CFI-7 (lock, unsent filter and record order untouched), CFI-11 (unset `DB_MAX_CONNS` gives 20 and no warning; a low
value warns and the server starts), CFI-12 (tests use a capturing mailer and an isolated database): all hold
For the orchestrator: CI on the push is still the final proof. Stage only the files listed in CF-B44b-ci-impl.md, plus the brief and the
test and review reports, so CF-B48b stays out of this commit.
