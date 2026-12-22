# CF-B44a: On-sale times: decode, store and serve

Story: https://www.notion.so/438074d920fe81259f2dd1ea98beebf9 (part 1 of 4)
Depends on: CF-B43a (done)
Checks: scripts/test.sh

## Goal
Each show knows when its tickets go on sale to the public and which presales come first, and the API says so.

## Context to read
- `docs/specs/on-sale.md`: "Source", "What a show carries", "Storage", "API". The contract.
- `CLAUDE.md`, "A show's status is a fact about the event": on-sale times follow the same path; read how status travels first.
- `internal/ticketmaster/events.go` (`Event`, `eventsResp`, `decodeEvents`), `status_test.go`.
- `internal/concerts/{types,dedup,search,discover,moved,events,artist_refs}.go`: `recordVote`, `takeVote`, `stampAsOf`, `RowOf`,
  `GroupEvents`, `EncodeSharedRow`.
- `internal/db/concerts.go`: `UpsertConcerts`, `upsertListed`, `upsertUnlisted`, `lockShown`.
- `internal/http/golden_contract_test.go`.

## What to build
Everything in those four sections of the spec. No Ticketmaster call is added: the fields are in answers already fetched. No setting.
The merge must stay right when merged shows are merged again (as status's per-ID votes do).

Docs: `docs/design.md` where `status` is described (columns, API), and one short bullet in `CLAUDE.md` after the status one. "The next is
0039" in `docs/conventions.md` is the orchestrator's; leave it.

## Out of scope
Reminders, email, push, the setting (CF-B44b). The site and the app. The share page. Digest and alert emails.

## Done when
Each by a named test:
- [ ] Decoding: a normal public start; `startTBD`; `startTBA`; missing `sales`; an unparseable time; year 1900; presales with and without
  names; a name holding "code" or "password" loses its name; descriptions and URLs appear nowhere in the decoded event.
- [ ] A listing cached before this release decodes as unknown and changes nothing about its status vote.
- [ ] Merging: earliest public start; the newest copy of one event ID wins in both orders; a canceled package beside a live listing does not
  set the time; presales are deduplicated, sorted and cut at the public start; merging merged shows equals merging the listings.
- [ ] Storage: a newer answer moves or removes the time; an older one changes nothing; a fallback answer keeps both the column and the
  body's `sales`; `on_sale_at` equals the body's `public_start`.
- [ ] The cached feed shows a changed on-sale time at the next read; learning one for the first time does not bump the generation.
- [ ] `sales` is in the feed, saved, cities feed and discover, absent when there is none, and in golden fixtures (one event with a public start and
  a named presale; the others unchanged). Existing fixtures change only by that addition.
- [ ] `DedupKey` and `EventKey` do not change with it.
- [ ] 0038 up and down work; the previous release's upsert still works on the migrated table.
- [ ] A full `scripts/test.sh` passes.

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator).

## Tests this task may change or remove
None, beyond regenerated golden files.

## Invariants
- CFI-1: nothing from Spotify; the presale name is Ticketmaster's text. CFI-3: added fields only. CFI-4: no new calls. CFI-8: keys do not
  move. CFI-10: nullable column; the body's new key is ignored by the release before.
