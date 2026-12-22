# CF-B47a review report

Verdict: PASS
Summary: Migration 0035, the three /me/cities routes, fanout, digest union, janitor and a per-(user, channel) send lock are
built as the spec and decision 0003 say, and fix round 1 landed in full, including the CLAUDE.md genre-pick cost line,
which the tester's Round 2 reported missing but is in the diff. The send lock keeps every sent-ledger rule: every writer of
`user_digest_sent` is under it (digest, instant notify, push; show notices use their own ledger), the record still follows
the send inside the lock, a crash releases the lock, and the retry sends once. Two small fixes, no blockers.

Findings:
- [Should fix] internal/http/cities.go:117: a label containing U+0000 passes validation, fails the INSERT and answers 500
  with an ERROR log (the tester's finding). Fix: after trimming, reject a label containing any control character
  (`strings.ContainsFunc(label, unicode.IsControl)`) with 400 "label must not contain control characters". Run the same
  filter over the geocoder's display name before truncating it. Add a table case to TestCityLabelRulesAndValidation.
- [Should fix] cmd/server/main.go:300: `sendLockWorkers = 5` restates `MaxWorkers: 5` at main.go:687. If one changes
  alone, the warning goes stale and nothing reports it. Fix: declare one package-level `const riverMaxWorkers = 5` with a
  comment, and use it in the QueueConfig and in the warning.
- [Note] internal/db/digest.go:101: during the send the lock's connection sits idle in a transaction. That is fine with
  no `idle_in_transaction_session_timeout` set, but if the shared RDS ever sets one, the lock drops mid-send without an
  error. A waiter's time also counts against river's default 60 s job timeout and EmailMaxAttempts (3). That is harmless
  at today's send times.
- [Note] internal/jobs/workers.go:800, push.go:46: opt-in is checked before the lock is taken, so someone who opts out
  while a job waits still gets that one send. The window is seconds, the same as before.
- [Note] internal/db/user_cities.go:61: the city's visit is inserted while the transaction is still open, so a
  concurrent PUT /location can count without seeing it. One account can reach 6 distinct places in a day, not 5. This is
  bounded and harmless.
- [Note] internal/db/janitor.go:74: a user with no `user_locations` row keeps every snapshot. That includes a deleted
  city's snapshot that an in-flight scan writes again after DeleteUserCity. Nothing reads it.
- [Note] CLAUDE.md:404: there is a stray blank line inside the constraints bullet list, after the new paragraph.

Invariants checked: CFI-1, CFI-2, CFI-3, CFI-4, CFI-5, CFI-6, CFI-7, CFI-8, CFI-10, CFI-11 all hold
For the orchestrator:
- CF-B47b can build on this as it stands. ScanConcertsArgs, LocationKey, per-city snapshots and enqueueNotifications
  need no change, and the send lock already covers the alerts that city scans raise. Put three things in its brief:
  (1) add a user-scoped `db.GetUserCity(ctx, pool, userID, id)` for `city=<id>` (404 when absent or another user's);
  (2) move the digest's union (workers.go ~829-885: dedupe the location keys, skip missing snapshots, union keys in
  first-seen order, merge ArtistRefs first-wins, sort by Date when more than one) into one function shared by the digest
  and the feed, so the two cannot disagree on which artist ID a show carries; (3) add one helper that turns a
  `db.UserCity` into a `concerts.Location`. That mapping is now spelled out five times (cities.go x2, workers.go x3).
- Decision 0003's cost paragraph still leaves genre picks out ("at most 30 ... at most 60"). With 5 genres x 3 pages a
  city costs up to ~45 permits, so two cities cost up to ~90. CLAUDE.md now says so, and the decision should match.
