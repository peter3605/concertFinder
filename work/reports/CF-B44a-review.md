# CF-B44a review report

Verdict: PASS
Summary: On-sale times follow status's path exactly: decoded from answers already fetched, voted per event ID, stored
under the same newest-answer guard, and served on `Event` only. One merge rule (`mergeSales`) serves listings, rows and
events. Small, matches the spec, and the tests would fail if it were wrong. Reviewed by reading; I did not rerun the scripts.

Findings:
- [Note] internal/db/concerts.go (`upsertListed`): confirms the tester's rollback point. The previous release rewrites
  `data` without `sales` and leaves `on_sale_at`, so after rolling back (without the down migration) and forward again the
  two disagree until that show's next accepted listing. Harmless here, since nothing reads the column yet; see below.
- [Note] internal/concerts/moved.go:`RowOf`: a Ticketmaster listing with no event ID is stored as `NoListing`, so a new row
  could hold `sales` in the body with a null column. Status already behaves this way, and such listings have not been seen.
- [Note] internal/ticketmaster/events.go (`eventsResp.Sales`): one wrongly typed value (`startTBD` as a string, say) fails the
  decoding of the whole page, as for every other field there. The types match the documentation; no real event was checked.
- [Note] internal/db/concerts.go (`upsertListed`): a row merged from several event IDs can change `sales` between scans that
  saw different subsets of them (artist listing, cut genre listing), and each change empties the feed cache. Status has the
  same property; it costs reloads, not correctness.
- [Note] internal/concerts/types.go:327: the `recordVote` comment is broken mid-sentence ("Sales. Per"); rewrap when next edited.
- [Note] CLAUDE.md: the status bullet still names only status and `superseded_by` as what bumps `ShowGeneration`; the new
  bullet supplies the rest, so the two are right only when read together.

Invariants checked: all hold.
- CFI-1: every new value is Ticketmaster's. CFI-2, CFI-5: no personal data is read or served.
- CFI-3: one optional field added; the current app decodes the regenerated fixture (implementer's iOS run).
- CFI-4: no new request. CFI-6: presale descriptions and URLs are not decoded, and names with "code" or "password" go.
- CFI-7: nothing is sent. CFI-8: neither key takes the new fields.
- CFI-10: nullable column and a partial index that is empty when built; the old upsert is tested on the migrated table; the
  down file works. CFI-11: no setting.

For the orchestrator:
- CF-B44b: have the reminder query also require the body's `sales.public_start` to equal `on_sale_at`, or it could announce a
  stale time after a rollback and roll-forward.
- docs/checklists/after-merge.md has no CF-B44 entry yet. The brief and spec promise one: Peter compares real events' `sales`
  (a normal on-sale, a to-be-announced one, one with presales) with what the feed returns.
