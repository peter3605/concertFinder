# CF-B43c: Show status: app

Story: https://www.notion.so/438074d920fe818b8792f9378aeba9b7 (part 3 of 3)
Depends on: CF-B43a (done)
Checks: scripts/ios-test.sh (and scripts/test.sh if a fixture changes)

## Goal
The app says when a show is canceled, postponed or rescheduled, and stops offering tickets for a canceled one.

## Context to read
- `docs/specs/show-status.md`: "API", "Notices" (push) and "Site, app and email cards".
- `ios/ConcertFinder/Core/Models/Models.swift`, `Features/Feed/EventCard.swift`, `Features/EventDetail/EventDetailView.swift`,
  `Features/Saved/SavedView.swift`, the push payload handling, `ModelDecodingTests.swift`.
- The golden fixture `ios/ConcertFinderTests/Fixtures/show-status.json`.
- `web/src/lib/show-status.ts`: the site's version of the same rules.

## What to build
- `Act` and `Event` decode `status` and `rescheduled_from`, both optional. Keep the raw string and derive an enum, as
  `billing` does, so an unknown value shows nothing and never fails decoding.
- One label view with text, used on the card and the detail screen: on the event when it has a status; on an act only
  when its status differs from the event's. "Rescheduled from Mar 4" formats the venue day without a time zone shift.
- The card reads the label out with the rest of its heading in VoiceOver.
- Canceled event, detail screen: the section is titled "Event page" instead of "Tickets", links are plain, and "Add to
  Calendar" is not offered. Directions stay. Saving stays.
- A notice push opens the same place as an alert for that show. If the payload already does, only a test.

## Out of scope
The widget (CF-B46), the version number (CF-B48), server changes.

## Done when
- [ ] Tests decode the fixture: each status, `rescheduled_from`, an unknown status, and none.
- [ ] Tests cover which label goes where: normal, all canceled, one canceled act on a normal night, one canceled act on a
  postponed night, a moved save.
- [ ] A test shows the venue day is the same in a time zone west and east of it.
- [ ] A test shows a canceled event offers no tickets and no calendar.
- [ ] A test covers opening a notice push.
- [ ] A cached feed written by the previous version still loads.
- [ ] A full `scripts/ios-test.sh` passes.

## After merge (Peter)
In `docs/checklists/after-merge.md`: the notice push on a real phone, with 1.3.0 (orchestrator).

## Tests this task may change or remove
None.

## Invariants
- CFI-2: nothing Spotify-specific is added. CFI-3: the app tolerates fields missing.

## Changes
- Fix round 1 (`work/reports/CF-B43c-test.md`). Outcomes wanted:
  - A show opened from Saved shows the label Saved knows, whichever list owns the bookmark. Saving and unsaving from that
    screen must keep reading and writing one list (`CLAUDE.md`, "An optimistic control must read and write the same
    list"). Label data may come from the other copy; the bookmark may not.
  - A push tap never shows a stale copy as current: reload first, or show the loaded copy and update it when the
    reload lands. If the reload fails, open what is loaded.
  - A push for a show that is not in the feed but is in Saved opens it from Saved. Only if neither has it does the "not in
    your feed" banner appear, and it appears on an empty feed too.
  - A tap that launches the app from closed opens the show once the person is signed in and the lists have loaded.
    First show by a test that it is lost today; if it is not, say so and change nothing.
  - Keep the tester's tests. Add one for each outcome.
- Decided: a push covering several shows opens the first by date. No list screen.
- Fix round 2, the last (`work/reports/CF-B43c-test.md`, "Round 2", and `work/reports/CF-B43c-review.md`). Build all of it:
  - **Which status shows on the detail screen:** the review's rule. Per act, matched by `dedupKey`, from the most recently read
    list holding that act, where no status means normal; the pushed copy only if no list holds the act. The event's status
    is worked out from the merged acts by the server's rule (`eventStatus`, `internal/concerts/events.go`), never copied.
    `rescheduled_from` per act from Saved, reading "rescheduled" only if the status is otherwise normal. Read time as the
    review defines it.
  - The tester's five problems, and both review blockers.
  - The four "Should fix". For a tap on a loaded show: open it at once, then reload and update.
  - Tests: the tester's; one canceled act beside one still on, opened from Saved (tickets and calendar stay, the act is marked);
    two taps in quick succession open only the second; a bookmark tap does not change which copy counts as newer;
    an interrupted Saved load leaves no error.
