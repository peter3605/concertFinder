# CF-B43c review report

Verdict: PASS (final, see "Round 2" at the end; round 1 below was CHANGES)

## Round 1: CHANGES

Summary: decoding, labels, cards and cold launch are sound. Merging two copies on the detail screen is not. The planned rule (most
recently read list wins) is right but incomplete: done per event, it hides tickets for live shows (finding 1). Read only; I ran no checks.
The plan, made complete (it then covers the tester's 1 to 3):
- Read time: `readAt` on `EventStore`, set by `load()` and `pollOnce()` to when the request was SENT, only on success. Not by a bookmark
  or bell tap; nil after `reset()`. The disk feed uses `Entry.cachedAt`, which old caches already have (no new key), capped at now.
- Status, per act by `dedupKey`: from the most recently read list holding that ACT; nil there means normal. `pushed` only if none does.
- `rescheduled_from`, per act: from Saved whenever Saved holds the act, however old. If the status is then nil, "rescheduled"; canceled
  and postponed stay. This matches `internal/http/saved_concerts.go`.
- Event status and day: worked out again from the merged acts, never copied. Flags, acts, links and the write stay with the one owner.
- The tester's 4: clear `pendingEventKey` in `onSignOut`, before the awaited deregister. The tester's 5: see finding 2.
Findings:
- [Blocker] ios/ConcertFinder/Core/Models/EventStore.swift:44: the event's status is copied from a copy that can hold fewer acts. On a night
  with A canceled and B on, the feed's event is normal but Saved's (A only) is "canceled", so the screen says "Canceled", "Event page", no
  calendar, though B still plays. Happens today from either tab; the plan would keep it. Fix: after merging acts, apply the server's rule
  (`eventStatus`, internal/concerts/events.go): most alive wins (normal or unknown, rescheduled, postponed, canceled); the day only if
  every act has the same one. Tests: that night opened from each tab shows "Tickets", with "Canceled" on A only, Saved being the newer list.
- [Blocker] ios/ConcertFinder/Features/Feed/FeedModel.swift:414: a second tap during the first one's reload cancels it (`.task(id:)`), but
  `openEvent` carries on: a loaded first show is pushed too, under the second; otherwise its banner can appear. Fix: a counter raised by
  `reset()` and by each `openEvent`; after every await, return without touching `path` or the banner if it changed or the task is canceled.
  The counter is needed because `reset()` can run before SwiftUI cancels. Test: two taps, first interrupted; one show on the path, no banner.
- [Should fix] ios/ConcertFinder/Features/Saved/SavedView.swift:19: `load()` has no `CancellationError` case, so a tap interrupted while it
  reads Saved leaves an error on the Saved tab, after `reset()` too. Fix: ignore cancellation as `FeedModel.load` does. Test it.
- [Should fix] ios/ConcertFinder/Features/Feed/FeedModel.swift:416: a tap on a loaded show now waits for the network, up to URLSession's 60 s,
  with nothing on screen; it used to open at once. Fix, the brief's other option: if the feed holds it, push it once, then reload; the
  screen reads through the lists and updates. If the reload drops the show, reload Saved too, without a banner.
- [Should fix] CLAUDE.md, "An optimistic control must read and write the same list": says nothing of labels from a second list. Fix: add that
  flags come from the owner, status per act from the newest read, the event's is worked out again, and a third list must supply
  `readAt`. Rewrite the `labelled` comment (EventStore.swift:34), which says only a missing label is filled.
- [Should fix] ios/ConcertFinder/Features/Saved/SavedView.swift:205: an act's label is its own VoiceOver stop, so "Canceled" is read without
  the artist; `ActRow` combines them. Fix: name and badge in one HStack with `.accessibilityElement(children: .combine)`.
- [Note] ios/ConcertFinderTests/ModelDecodingTests.swift:377: `BundleMarker`'s braces were split for no reason; put them back.
Invariants checked: CFI-2, CFI-3, CFI-6, CFI-8, CFI-12 hold. CFI-5: the tester's 4 and 5 cross accounts on one phone; fixed as above.

## Round 2 (final)

Verdict: PASS
Summary: both blockers, the four "Should fix" and the note are fixed. The merge follows the agreed rule and `eventStatus` in
internal/concerts/events.go; the bookmark still reads and writes one list. Read only: I ran no checks and rely on the tester's full run.
Findings:
- [Should fix] ios/ConcertFinder/Features/Feed/FeedModel.swift:420: the doc comment on `openEvent` says "The feed is read first even when it
  holds the key", the opposite of the code, and could lead someone to undo the open-at-once behaviour. Fix: replace that paragraph with: a
  show the feed holds opens at once and is then reloaded, because a status notice is about a change since the feed was loaded and the key does
  not change with it; the screen reads through the lists and updates; a failed reload leaves the loaded copy; a show the feed does not
  hold is looked for after the reload, then in Saved, before the banner. Comment only; it can go with the next iOS change.
- [Note] ios/ConcertFinder/App/RootView.swift:112: this paragraph still explains clearing the key by `onChange`; the next one says why it is
  `task(id:)`. The reason holds for both; reword when next touched.
- [Note] The tester's four other low findings (round 3) are real by reading, and none breaks the brief, the spec or an invariant.
Invariants checked: CFI-2, CFI-3, CFI-5 (sign-out clears the held key and ends an open tap), CFI-6, CFI-8, CFI-12: all hold
For the orchestrator: still open from round 1, outside this task: web/src/components/event-card.tsx:125 compares an act's status with the
event's but not its `rescheduled_from`, which the spec asks for ("The same when its `rescheduled_from` differs"). Two saves on one night
moved from different days show "Rescheduled" with no day on the site; the app shows both. Fix it before CF-B43 as a whole is closed.
