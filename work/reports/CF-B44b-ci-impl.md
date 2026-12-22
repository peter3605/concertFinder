# CF-B44b-ci implementation report

Status: DONE
Summary: `testdb.Isolated` now gives a pool of `db.DefaultMaxConns`, concurrent-send tests have a 20s deadline, and a test pins the production margin.

Reproduced: with `testdb.Isolated` temporarily at 4 connections and the test unchanged, `TestTwoOnSaleSendsAtOnceSendOneMessage`
hung until `-timeout 40s`, stuck in `WithSendLock` / `Pool.Acquire`. With the deadline added, the same pool fails in 20s with "sends did not
finish in 20s with a pool of 4: ...". With the pool at `DefaultMaxConns` it passes. The temporary edit is reverted.

Files changed (this task only):
- internal/testdb/testdb.go (changed): `Isolated` opens `db.DefaultMaxConns` connections, not max(4, CPUs)
- internal/jobs/send_pool_test.go (new): `sendsAtOnce` deadline helper and the margin test
- internal/jobs/on_sale_more_test.go (changed): deadline on the four-sends test
- internal/jobs/cities_test.go (changed): deadline on the two-instant and two-push tests
- internal/jobs/cities_verify_test.go (changed): deadline on the digest and instant race
- internal/jobs/args.go (changed): `MaxWorkers = 5`
- cmd/server/main.go (changed): `riverMaxWorkers` replaced by `jobs.MaxWorkers`
- internal/db/digest.go (changed): `WithSendLock` comment on the two connections per send
- work/reports/CF-B44b-ci-impl.md (new): this report

Done when:
- Hang reproduced on 4 and gone with the fix: above
- Tests exist, four-sends still asserts one email: `TestEveryWorkerSendingAtOnceFitsTheDefaultPool`, `TestTwoOnSaleSendsAtOnceSendOneMessage`
- Full run passes: below; CI is the orchestrator's

Checks: scripts/test.sh: full run, last line "== all checks passed" (narrowed `./internal/jobs ./cmd/server`: 169 passed, 0 skipped).
The full run included the uncommitted CF-B48b files. scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none
Tests changed or removed: setup and context only in the three test files above; no assertion changed, none removed
Deviations from the brief: the worker count was already a named constant and the low-`DB_MAX_CONNS` warning already existed (CF-B47),
so neither is new. The constant moved from `main` to `jobs` so the margin test can run the real sender against it. The warning is inline in
`main` and has no test.
Questions for the orchestrator: none
