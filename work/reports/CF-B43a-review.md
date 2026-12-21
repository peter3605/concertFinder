# CF-B43a review report

Verdict: PASS (final, see "Round 2" below; round 1 was CHANGES)
Summary: Read against the spec and decision 0002, before the last fix round. The status vote, ledger, send order and labels are sound.
Two routes send notices for changes that are not news; both follow the spec's wording. I ran no tests: findings come from reading the code.
The tester's four failures and its listed low findings are not repeated.

Findings:
- [Blocker] internal/db/show_status.go:67 (`MoveSaves`): a move makes an old status look new (CFI-7; spec "Moved show"). The new row X is
  inserted with `status_changed_at = now()`, while the save keeps its old `saved_at`. Only people with a notice row are protected. If a show
  was already postponed when saved, or postponed in April with alerts switched on in May, then moving it while still postponed sends
  "Postponed". The brief rules out both (save after the change; change older than 48 hours).
  Fix: in the same transaction, when X.status = Y.status, set X.status_changed_at to Y's if Y's is earlier or NULL. Keep the notice-row
  copy. Test both cases, and that a change Y's saver is still owed (under 48 hours, unsent) is sent once after the move.
- [Blocker] internal/db/concerts.go:114 with internal/concerts/search.go:622 (`stampAsOf`): the first scans after deploy announce a backlog
  (CFI-7; spec "Storing a scan"). Rows from before 0033 have no status, so a show canceled or postponed weeks ago gets
  `status_changed_at = now()` when first read, and everyone who saved it is notified, even if they saved it after the change. Excluding rows
  with a NULL `as_of` is not enough: a listing cached before the deploy has no status, reads as normal and gives the row an `as_of`; the
  next fetch then looks like a change.
  Fix: (a) `decodeEvents` sets a serialized `StatusKnown bool` (omitempty) on every event. (b) A cached event without it does not vote and
  keeps a zero `AsOf`; `RowOf` stores that as NULL when the row has event IDs, instead of now. (c) On conflict with a row whose `as_of` is
  NULL, store the status but leave `status_changed_at` as it is. An insert still sets it. Tests: old row then canceled: label, no notice;
  old row, old cached listing, then canceled: the same; known normal, then canceled: notice.
  Cost: a cancellation first seen by those scans is labelled but not announced.
- [Should fix] internal/concerts/moved.go:87 (`ApplyMoves`): one query per stored row, inside the 15 s `persistBudget` that the snapshot write
  still needs (jobs/workers.go, `persistScan`). A genre scan stores hundreds of rows, and each act on a festival ID reloads and decodes every
  other act's body. If the budget runs out, the snapshot is not written and river repeats the scan.
  Fix: one `MoveCandidates` call with all the batch's IDs, decode each candidate once, and match in Go by artist key and ID.
- [Should fix] internal/db/show_status.go:74: whether X is newer than Y is checked in Go before the transaction. If another scan stores a
  newer Y in between, that Y is replaced by an older X. Fix: pass X's `as_of` and add `AND (as_of IS NULL OR as_of < $3)` to the UPDATE.
- [Should fix] internal/db/concerts.go:54-63: do this with the tester's failures 1 and 2. Clearing `superseded_by` also brings a row back to
  feeds, but moves the generation only if the status changed too or a move follows. Fix: in one transaction covering both upserts, read
  `status` and `superseded_by` with `FOR UPDATE` in key order, upsert with RETURNING of both, and bump after commit if either differs on
  an existing row. That replaces `statusWillChange`.
- [Should fix] CLAUDE.md:303 and docs/design.md:710: update both with the two blocker rules (what counts as news; a move keeps the time).
- [Note] internal/db/saved_concerts.go:28: the key is resolved before the insert, so a move between the two leaves the save on the replaced
  row, and later moves skip replaced rows. Very small window. Resolving inside the INSERT statement would narrow it.
- [Note] internal/jobs/workers.go:906: `sendKeys` is built, then rebuilt after `dropCanceledNow`; the first loop can go.

Invariants checked: CFI-1, 3, 4, 5, 6, 8, 10, 11 hold. CFI-7 does not (both blockers). CFI-2: nothing here calls Spotify.
For the orchestrator:
- Both blockers need spec edits. Under "Moved show": X keeps Y's `status_changed_at` when the status is the same. Under "Storing a scan": a
  status first learned over a row with no `as_of`, or after a listing cached before this release, is stored but is not a change.
- Spec gap, not in the brief: a move needs a different venue day, so a show moved to another room on the same day, or a renamed venue, gets a
  new key; the save stays on the old row, still shown as live. Matching on a different `dedup_key`, and setting `moved_from` only when the
  day differs, would cover it. Your decision: include it in this round or file a story.
- `decodeEvents` skips an event with no date. If Ticketmaster removes the date when it postpones, no status is stored and no notice goes out.
  Add "does a postponed event keep its `localDate`?" to the CF-B43 line in after-merge.md.
- docs/conventions.md still says the next migration is 0033; it is 0034, also for CF-B42a's stash.

## Round 2 (final, after fix round 2)

Verdict: PASS
Summary: Both blockers, all four "Should fix" and the loop Note from round 1 are fixed as described, each with a test that names the case.
Round 2 adds no blocker. I read the code and tests and ran nothing; the last full run is the tester's (920 passed, "== all checks passed").

Round 1 findings:
- Blocker 1, a move made an old status look new: fixed. `MoveSaves` takes the old `status_changed_at` when it is earlier or null, in the move's transaction.
- Blocker 2, backlog after a deploy: fixed. `StatusKnown` decides who votes and who gets an `as_of`; over a null `as_of` the time is left alone.
- One query per row in `ApplyMoves`: fixed, one lookup per batch. "Newer" checked outside the transaction: fixed, it is in the UPDATE.
- Generation: fixed. One transaction, compared with RETURNING, bumped after commit. CLAUDE.md and design.md: both rules are there.
- The first Note (save during a move) was left out by the brief. After-merge.md and conventions.md are updated.

Findings:
- [Should fix] internal/concerts/moved.go:30 (`RowOf`) and internal/db/show_status.go:32 (`MoveCandidates`): leftovers from this round. `now` is
  discarded (`_ = now`), and `exceptKey` is always "". `OwedNotice.ArtistRef` is also loaded and never read.
  Fix: remove the two parameters and the field, and update the callers and tests.
- [Should fix] internal/db/show_status.go:77 (`MoveSaves`): it does not check that the new row X is itself live. If X was already replaced by Z,
  and Y (an older day, first stored after that) is still live, an older cached listing of X that is newer than Y moves Y's saves
  onto X. They then show a replaced day, get no notice, and later moves skip X. Needs three days of one event, so rare; read, not run.
  Fix: resolve `newKey` with `ResolveSuperseded` inside the transaction and move to that row; do nothing if it is `oldKey`. Test it.
- [Note] internal/db/concerts.go:184: a row another scan inserts between the locking read and the upsert is not in `before`, so a status change
  on it does not move the generation. Two scans must store the same new show at once, and a feed must be cached in between.
- [Note] internal/concerts/dedup.go:208: a merged show takes the newest `as_of` of its listings, as the spec says. So a fresh listing of a VIP
  ID beside an older "normal" one of the main ID stamps "normal" with the fresh time, and can hide a newer stored cancellation until
  the older listing is fetched again (up to 12 hours). Needs the two IDs to come from listings cached apart.
- [Note] The tester's deadlock (listed and fallback-only rows locked separately) is confirmed by reading. Nothing wrong is stored.

Invariants checked: CFI-1, 2, 3, 4, 5, 6, 7, 8, 10, 11 all hold.
For the orchestrator:
- Put both "Should fix" items in the next server task with the deadlock; all three are in the same two database files and `moved.go`.
- A moved show leaves other people's feeds at once, but its new day appears there only after their own next scan. This follows the spec.
