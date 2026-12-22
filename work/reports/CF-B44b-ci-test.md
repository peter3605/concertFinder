# CF-B44b-ci test report

Status: PASS
Checks: scripts/test.sh: 1175 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        (the run included the uncommitted CF-B48b files)
        scripts/ios-test.sh: not needed

Done when:
- Hang reproduced on 4, gone with the fix: seen myself. With 4-connection pools `TestTwoOnSaleSendsAtOnceSendOneMessage` fails at its
  20s deadline ("sends did not finish in 20s with a pool of 4: ..."); with the real `testdb.Isolated` it passes.
- Four-sends test still asserts exactly one email: checked by reading the diff; only the context changed. The two-instant, two-push and
  digest/instant race tests likewise.
- Production margin: proven by `TestEveryWorkerSendingAtOnceFitsTheDefaultPool`. It holds five sends in flight together; on a pool of 5
  it fails at the deadline, so it does detect starvation. It also asserts `DefaultMaxConns >= 2*MaxWorkers`.
- Worker count is one constant: checked by reading `cmd/server/main.go`; River and the warning both use `jobs.MaxWorkers` (still 5).
- Startup warning, never refuses (CFI-11): checked by reading `main.go`; it only logs. It is inline in `main` and has no test.
- `WithSendLock` comment: checked by reading `internal/db/digest.go`.
- CI on the push: not proven here; the orchestrator's final proof.

Other tests that could starve 4 connections: none found.
- Ran all Go packages with every test pool at 4 connections: `testdb.Isolated` and the helpers that call `pgxpool.New` on the shared
  database. Done with `scripts/test.sh --go -overlay=... ./...`; copies in the scratchpad, the tree was not edited.
  Result: 1173 passed, 2 failed, 1 skipped. The two are the four-sends test (the hang) and the margin test, which stops at its own
  assertion that the pool is `DefaultMaxConns`. That run fails by design and is not the verdict above.
- By reading: `WithSendLock` is the only non-test code found that holds a pooled connection while its work takes another. The two-send
  tests need at most 3. The tests that hold a transaction beside goroutines (cities race, generation race, event-key race, on-sale record)
  need at most 4.
- `migrate_concurrent_test.go` runs 4 migrators on a pool of 2 on purpose; each uses one connection throughout, so it cannot starve.

Tests added: none; the implementer's cover the brief.

Failures: none

Beyond the brief:
- Trivial: the comment above the warning in `main.go` (older than this task) says five workers sending to one user can hold ten. For
  one user it is six (five lock connections and the holder's second); ten is for five different users. The threshold is right.
Notes: limiting the pool to 4 copies the runner's pool size, not its CPU count or speed. The skipped test is `TestJSONLDViability`, which
needs a DSN that `scripts/test.sh` unsets.
