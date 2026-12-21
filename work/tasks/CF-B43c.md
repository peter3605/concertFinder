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
