# CF-B44b: On-sale reminders

Story: https://www.notion.so/438074d920fe81259f2dd1ea98beebf9 (part 2 of 4)
Depends on: CF-B42a, CF-B43a, CF-B44a (done)
Checks: scripts/test.sh

## Goal
People who saved a show, or get alerts for one of its artists, get one reminder before tickets go on sale to the public, on the channels they
already use, once Peter turns the setting on.

## Context to read
- `docs/specs/on-sale.md`, "Reminders" (the contract) and "Storage"; `docs/decisions/0002-*.md`, `0004-*.md`.
- `CLAUDE.md`: "The already-sent ledger is keyed by channel", "A show's status is a fact about the event", "Extra cities (CF-B47)".
- `internal/db/show_status.go` (`ListOwedShowNotices`, `RecordShowNotices`, `MoveSaves`), `internal/jobs/show_notices.go`,
  `internal/jobs/args.go`, `internal/email/notice.go`, `cmd/server/main.go` near the hourly job.
- `internal/db/janitor.go` and `internal/jobs/workers.go` (`SendDigestWorker`: which snapshots are a person's current ones),
  `internal/db/subscribed_artists.go`, `concert_snapshots.go` (`artist_refs`).
- `internal/config`: a neighbouring optional whole number; `.env.example`.
- `work/reports/CF-B44a-review.md` (notes).

## What to build
- Everything in the spec's "Reminders" section except the words in the two clients. Keep status notices exactly as they are: other
  args, other message; share the delivery and ledger code rather than copying it.
- The query also requires the body's `sales.public_start` to equal `on_sale_at`: after a rollback and a new deploy they can disagree,
  and a stale time must not be announced.
- The artist match uses the person's own `artist_refs` and their own alerts. Only current places count: home, plus extra cities where the
  account may have them. A snapshot of a place they left does not.
- **Tolerant decoding** (from CF-B44a's review): a `sales` value of an unexpected type or shape, at any level, reads as unknown and never fails
  the page or the event. The rest of the event decodes as today.
- The comment in `recordVote` (`internal/concerts/types.go`) that breaks off mid-sentence.
- The setting in `internal/config` and `.env.example`, logged at startup like its neighbours. `scripts/render-env.sh` turns any parameter into
  a line, so nothing else needs it; check that `docker-compose.box.yml` passes it on.
- Email preview golden files for one show and several, as the other emails have.
- Docs: `docs/design.md` (job, ledger kind, setting), the on-sale bullet and the environment list in `CLAUDE.md`.

## Out of scope
The site and app. Presale reminders. A new opt-in. Changing when status notices go out.

## Done when
Each by a named test, with an injected clock:
- [ ] Setting unset or 0: the sweep queues nothing and asks nothing; an invalid value stops startup; the server starts with it unset.
- [ ] A saver gets one email and one push, by which switches are on; both switches off gives nothing; email without an address nothing.
- [ ] An alert holder who did not save the show gets one; a person with the show in their feed but neither saved nor alerted gets none; a
  show only in a snapshot of a place they left gives none; a second city of an account that may have one gives one.
- [ ] Both saved and alerted, or two acts of one bill: one reminder per channel, also when the second act's row appears after the first was sent.
- [ ] Not yet inside the lead time: none. Already on sale, even by a second: none. Canceled, postponed, replaced, past: none.
- [ ] On-sale moved later before sending: nothing at the old time, one at the new. Moved after sending: no second one.
- [ ] A show moved to another day after the reminder: no second one for a saver or for an alert holder.
- [ ] A restart between queuing and sending, and a failed send: exactly one message in the end. A failed send whose on-sale has passed by the
  retry sends nothing.
- [ ] The time reads in the venue's zone with its short name, across a day line and in both halves of the year; no or unknown zone reads UTC.
- [ ] Column and body disagreeing: none.
- [ ] The email has the unsubscribe link and headers of the others; names from Ticketmaster are escaped in HTML and safe in the subject.
- [ ] One person's reminder never carries another's shows.
- [ ] Odd `sales` shapes (string, array, number for a boolean, object for a time) leave the event decoded with unknown on-sale.
- [ ] Status notices behave as before: their tests pass unchanged. A full `scripts/test.sh` passes.

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator).

## Tests this task may change or remove
None.

## Invariants
- CFI-1, CFI-5: the query is per person; an artist match uses only their own snapshot; logs carry user IDs only. CFI-4: no Ticketmaster call.
- CFI-7: existing opt-ins only, one per channel, recorded after sending. CFI-11: unset is off. CFI-12: no real mail or push in tests.

## Changes
- Fix round 1 (`work/reports/CF-B44b-review.md`): the blocker and the Should fix, as the review words them, with the tests it lists. The spec's
  "Once" paragraph has been amended; `CLAUDE.md` and `docs/design.md` follow it. Status notices keep their behaviour: their own
  move-during-send gap is not part of this task.
