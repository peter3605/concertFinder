# CF-B45a review report

Verdict: CHANGES
Summary: Before the first fix round. Escaping, headers, limiter, route order, migration and the CF-B43 leftovers (bar one comment) are sound. The amended spec is right in direction (`tm_lineup` fixes CFI-1 without touching
DedupKey, CFI-8) but not complete: S1-S7. The tester's findings are not repeated. All by reading; I ran no checks.

Spec, to amend before the fix round:
- [Blocker] S1, site share title (CFI-1, CFI-5). `web/src/lib/share.ts:28` builds the `navigator.share` title from the sharer's feed: Spotify spellings, and only the acts they follow ("Alpha and 2 more"). Apps put that title in
  the message. The spec says only "title and URL". Fix: the shared title is `event.name`, else "Concert at <venue>", never act names; same for the app (CF-B45b). The button's accessible name may keep them.
- [Blocker] S2, stale sibling rows. One bill's rows come from different people's scans. If A's row is newly canceled and B's follower has not been scanned since, B's old row outvotes it (most alive wins) and the page sells tickets
  to a canceled show. Likewise a bill moved to a new day where only A's row was replaced shows the old day. Fix: first ignore a live row when all its `tm_event_ids` (at least one) are on a row with a newer `as_of`: a sibling with
  the same key, or the row a sibling was replaced by. If none are left, redirect to that replacement.
- [Blocker] S3, title rule. `Event.Name` comes from `titleWorthShowing`, which compares with the matched acts' names, so the title changes with who is followed, and "mkb" beside "Machine Kelly Band" gives a promoter's title that
  repeats the artist. With no lineup, a genre or discover act is named after the event, so the name is dropped and the page says "Concert at" though it has a title. Fix: use the rows' raw `EventName`, dropped only when it equals
  (`Normalize`) a lineup name. With no lineup, keep it. State the `og:title` for that case too.
- [Should fix] S4, discover-only shows. "Whose names" covers only `concerts` rows. The candidate set cuts a bill to `DiscoverMaxActs` (4), so a 40-act festival reads as 4. Fix: `discoverConcerts` carries the full lineup in the
  same `json:"-"` field, and the page uses it.
- [Should fix] S5, time and order. "When a single act has one" must mean a one-name lineup: `show.go:286` counts matched rows, so a big bill with one followed act shows its time (and hints at that). Union order is unstated, and
  `show.go:157` sorts by the stored name. Fix: rows by start, then `dedup_key`; names deduplicated by `Normalize`, through `dropCombinedLead`; "<n> more" counts the full list.
- [Should fix] S6, fill retry. "Tried again" has no limit; a database outage or closed pool would loop forever. Fix: 3 tries with a short, cancellable wait, then log, go on to the next batch, and let the next start pick up the
  rest.
- [Should fix] S7, invite link. Name the parameter, e.g. `/login?ask=1`: Create an account tab, `InviteRequest` already open. Not `invite` (the app claims `/login?invite=`) and not `error`. With invites off, just that tab.

Findings in the code, not covered above:
- [Blocker] internal/http/discover.go:145: inside the 30 s backoff after a failed first load, `load` returns nil and no error, so the page answers 404 where the spec now wants 503. Handling `err` in show.go is not enough. Fix:
  return an error there when no set is held (`Get` still answers 200 with an empty list). Test two requests in a row.
- [Should fix] internal/http/show.go:105: every unknown key hashes and normalizes the whole candidate set (up to 2,000 cached listings), for a stranger, on a shared 2 GB box. Fix: build an event-key index once, when the set is
  loaded.
- [Should fix] internal/concerts/target_test.go:19: the edited comment lost its verb ("...in concert_cache, and the shared test database, where..."). Fix: "...in concert_cache of the shared test database, where other packages'
  tests read whole tables...".
- [Should fix] CLAUDE.md, docs/design.md, `ShowHandler` comment: they say the shared row holds nothing of a viewer's; its artist name can be Spotify's. Fix with the code: names come only from `tm_lineup`, and why; add the column,
  the 503 and the trailing slash.
- [Note] show.go `labelOf`/`showAct.Label`: `RescheduledFrom` is never in a shared row and acts are no longer labelled; delete both.
- [Note] The new column needs: `Lineup` tagged `json:"-"` (or it enters `concerts.data`), 0034's down file dropping it, the fallback upsert leaving it alone. This task's own show tests assert stored names and will change; the
  brief should allow it.

Invariants checked: CFI-1, CFI-5 do not hold (tester's failure 1, S1). CFI-2, 3, 4, 6, 7, 8, 9, 10, 11, 12 hold.
For the orchestrator: "worded as the site does today" has no source: the site has no such line, so fix the wording in the spec, and show it when a Ticketmaster lineup is used too, not only a link. A show moved twice answers 404
from its first link; redirecting to the direct replacement, even if itself replaced, would reach the live page one step per request. Your call.

## Round 2 (after fix round 1, against the spec as amended since; an extra review before the last fix round)

Verdict: CHANGES
Summary: Close and well built. Names come only from `tm_lineup`, stale rows are dropped, 503 and 404 are kept apart, the fill is bounded, the migration
is safe. One bug beyond the tester's four, docs that are now wrong, and one weak test. All by reading; I ran no checks.

Round 1 findings: S1, S2, S4, S6, S7 and all the code findings are fixed. S3 (title) and S5 (time) are fixed except for the tester's failures and the
blocker below. The docs finding is fixed except for the wording below.

Findings (the tester's four and the points the amended spec settles are not repeated):
- [Blocker] internal/http/show.go:379: the time can belong to an act the page does not name. `e.Date` is the earliest start over all rows, including rows with
  no lineup. Alpha's Ticketmaster row (lineup "Alpha", 8 PM) beside a fallback-chain row for another act (no lineup, 7 PM with an offset, from that artist's
  own site) shows Alpha at 7:00 PM: a wrong time, and a hint at an act the page withholds. Leaving out canceled rows does not cover it. Rare, but real.
  Fix: with a one-name lineup, take the earliest start among the kept rows whose `Lineup` is not empty, and apply the existing venue-clock test to
  that time. Test: those two rows give 8:00 PM and no 7:00 PM.
- [Should fix] CLAUDE.md (share page bullet), show.go:36 and :300, docs/design.md (share page paragraph). The bullet and show.go:36 say a show with no lineup reads
  "Concert at <venue>"; that needs no title either. The bullet says the share sheet "carries the same title"; it carries the client's `event.name`, which can
  differ. show.go:300 says "the first row's raw event name". design.md limits `no-store` to "a 404 or redirect". Fix: "with neither a lineup nor a title"; "the
  client's `event.name`, else 'Concert at <venue>', no artist"; "the first title that equals no lineup name"; `no-store` on everything but a
  200. Also say that canceled rows are left out while the show is on.
- [Should fix] internal/http/show_test.go, end of TestShowPageCanceledHasItsLabelAndNoTicketButton: the postponed half looks for `class="button"`, which the App Store
  link always has, so it passes with no ticket button. Fix: use the `ticketButton` helper.
- [Note] For the canceled-rows change: work out the event's status from all kept rows first. If it is not canceled, remove the canceled rows and call `GroupEvents`
  again, so time, links and venue spelling all follow. Filtering only in `titleOf` and `billOf` leaves links and time wrong. Test the links too.
- [Note] For "compare as written": one helper for `billOf` and `titleOf` (`Normalize(n)`, or `n` itself when that is empty), or a title "???" equals a lineup
  name "!!!". `dropCombinedLead` already skips empty names.
- [Note] For the button's name: build it in its own function. `navigator.share` must keep using `showTitle`, and TestSiteShareTitleNamesNoArtist rightly fails if that
  reads acts. Change the button's `title` attribute with its `aria-label`.
- [Note] show.go:403: a canceled show with several links reads "Ticketmaster event page", where the spec says "Event page". Telling them apart is better; keep it.
- [Note] internal/http/discover.go:190: the index holds a second copy of every candidate; `map[string][]int` into `candidates` would use less memory.
- [Note] web/src/pages/login.tsx:96: the `?ask=1` comment sits on `invite`; move it to `tab`. web/public/robots.txt:1 says only the landing and policy pages are
  readable signed out; `/shows/` now is too. Its rules are right: a crawler must fetch the page to see `noindex`.

Invariants checked: CFI-1 to CFI-12 all hold, except CFI-5 marginally, by the time above.
For the orchestrator:
- The spec's time rule should say whose time: "the earliest start among the rows with a lineup". It should also allow the canceled-link wording above.
- "All on a row with a newer `as_of`" can mean one row holding every ID, or a newer row for each. The code does the second, the better reading; say so.
- An "Official site" link from a fallback-only row can name an act the lineup leaves out. "Ticket links by priority" allows it, so it is not a finding. To close it:
  when any row has a lineup, show only links from rows with one.

## Round 3 (final, after fix round 2, against the spec as amended)

Verdict: PASS
Summary: `showEvent` now applies each rule once and in the spec's order. It works the status out from every row, drops canceled rows while the show is
on, drops rows with no lineup when another row has one, and groups once. Title, bill, time and links all follow from that one grouping. The docs say what
the code does. By reading, plus the tester's round 3 full run, whose "== all checks passed" came after the last code edit (show.go 15:02, run 15:07).

Earlier findings: all fixed. Round 2's blocker: the time comes from the kept rows only (TestShowPageTimeIgnoresARowWithNoLineup, which also covers
the link). Docs: CLAUDE.md, design.md and the show.go comments now say "with neither a lineup nor a title", that the share sheet carries the client's
`event.name` and no artist, that a title is "the first that equals no lineup name", `no-store` on everything but a 200, and that canceled rows are dropped. Weak test:
the postponed half uses `ticketButton`. Notes: one regroup, the `nameKey` helper, `shareButtonLabel` on both `aria-label` and `title` (`showTitle`
unchanged), the `map[string][]int` index, the `ask=1` comment, robots.txt. The 429 is now `no-store`: `Mount` sets the header before the limiter runs.

Findings:
- [Note] internal/http/show.go `showEvent`: an answer with no Ticketmaster listing does not vote on status, but its row still counts as "normal" when
  rows are grouped. So a bill whose Ticketmaster rows are all canceled, beside a fallback-chain row for another act, reads as on. That fallback row's own
  link is then the only one shown. The spec sets this rule ("status first, from all rows"), the feed behaves the same way, and
  TestShowPageLabelComesFromEveryRow pins it, so this is not a finding against the code. If it should change, change `show-status.md` for both.
- [Note] The tester's matinee case: the past-show floor is applied per row before the status is worked out, so a bill's page can change during its own
  evening. The spec accepts this in "Finding the show" step 5. No action needed.
- [Note] docs/specs/share-page.md was saved after the tester's run (15:07:58). Its current text matches the code on each rule I checked: time, canceled-link
  wording, row dropping, 429.

Invariants checked: CFI-1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12 all hold. Names come only from `tm_lineup` or a cached listing, and `Lineup` is `json:"-"`
(CFI-1, 2). The page reads no user table, session or cookie (CFI-5). `EventKey` and `DedupKey` are unchanged (CFI-8). No Ticketmaster call (CFI-4). Both
columns are nullable, the down file drops them, and the fill runs in the background and cannot stop the start (CFI-10, 11). No API field was added (CFI-3).
For the orchestrator: add the after-merge check from the brief (paste a link into Messages, check the preview) to `docs/checklists/after-merge.md`
before the commit. It is not in the working tree yet.
