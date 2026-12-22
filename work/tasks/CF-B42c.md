# CF-B42c: Alerts for picks: app

Story: https://www.notion.so/438074d920fe81de8bd8cf115cf57dc1 (part 3 of 3)
Depends on: CF-B42a, CF-B42b, CF-B42d (done)
Checks: scripts/ios-test.sh

## Goal
In the app, a person can turn on an alert for an artist where they pick them, or for all their picks with one switch in onboarding,
and is then led to push or email. iOS asks for notification permission only when they choose push there.

## Context to read
- `docs/specs/pick-alerts.md`, "Routes" and "Site and app" (the app lines). The wording there is the copy to use.
- The site's version, for behaviour to match: `web/src/components/alert-prompt.tsx`, `picks-editor.tsx` (`toggleAlert`),
  `web/src/pages/welcome.tsx` (`PicksStep`), and `work/reports/CF-B42b-review.md` (the race and the notes).
- `ios/ConcertFinder/Features/Picks/{PicksModel,PicksEditor}.swift`, `Features/Onboarding/{OnboardingModel,WelcomeView}.swift`,
  `Core/Networking/APIClient.swift`, `Core/Models/Models.swift` (`ArtistPick`), `Core/Push/PushRegistrar.swift`,
  `Features/Settings/SettingsView.swift` (how it turns push and email on), `Features/Feed/{FeedModel,FeedView}.swift` (bells, and the
  existing notifications hint).
- Fixture `ios/ConcertFinderTests/Fixtures/artist-picks.json`; `ios/ConcertFinderTests/SignInAndPicksTests.swift` (the pattern).

## What to build
- `ArtistPick.alerts` decodes as optional; absent means the server is older than this build, and then no bell or switch shows.
- API: `setPickAlerts(enabled:)` for `POST /api/me/picks/alerts`; removing a pick always sends `?alerts=off`.
- **Settings' picks page:** a bell beside each artist's remove button, label "Alerts for <name>", with its state in the
  accessibility value; the line under the list from the spec. Optimistic with rollback and a visible error, one request per artist at
  a time, through the existing subscribe and unsubscribe calls with `tm:<attraction_id>` and the pick's name. A 409 there means the
  alert limit, and says so. The bell and the feed's bells for that artist agree after either is pressed (without a new fetch
  loop: patch the held copies, or reload picks when the page appears, as it does today).
- **Onboarding's picks step:** no bells; the one switch, off by default, shown once an artist is picked. "Show my concerts" sends
  `POST /picks/alerts` only when the switch is on. It is disabled while an artist is being added or removed, and artists can't be
  changed while it works. If the call fails the person still reaches the feed and sees the spec's message there once.
- **The prompt** ("How should we tell you?"), one view used by both, shown when an alert was just turned on and neither
  `push_opt_in` nor `instant_notify_opt_in` is on, once per visit to the screen:
  - "Notifications": asks iOS for permission here and nowhere earlier, registers, then sets `push_opt_in` as Settings does. If iOS
    says no (now or before): the spec's sentence and a button that opens the app's page in iOS Settings; email stays offered and
    `push_opt_in` is not set.
  - "Email": sets `instant_notify_opt_in`. With no address (409 `email_required`), offer adding one with the existing
    `EmailAddressSections`, and set the opt-in after it is confirmed only because the person pressed Email.
  - "Not now" leaves the alert on. Every failure shows a message and leaves the prompt usable.
  - The signed-in profile held by the app is updated, so Settings shows the same switches.
- Decide permission through a small protocol or closure so tests can fake iOS's answer; no test shows the system prompt.
- Sign-out drops everything new, and a late answer after sign-out changes nothing (the session gates in `PicksModel` and
  neighbours: check that each new request is covered).

## Out of scope
The version number, store text and privacy text (CF-B48b). Genre alerts. The Artists tab. Cities (CF-B47d, stashed): do not touch
`FeedModel`'s loading or polling beyond what a bell patch needs.

## Done when
Each by a named test:
- [ ] `artist-picks.json` decodes `alerts`, and a response without it shows no bell.
- [ ] Bell on and off send the right requests (`tm:` with a literal colon, the name), roll back on failure with a message, and ignore
  a second tap in flight; 409 says the alert limit is reached.
- [ ] Removing a pick sends `?alerts=off`.
- [ ] Onboarding: switch off sends nothing; on sends one request; a failure still ends onboarding and leaves the message for the feed;
  Continue is not possible while an artist change is in flight.
- [ ] The prompt shows only when both channels are off. Push allowed sets `push_opt_in`; refused sets nothing and offers iOS Settings;
  email sets `instant_notify_opt_in`; no address leads to adding one; "Not now" sends nothing.
- [ ] Permission is never asked before "Notifications" is pressed in this flow.
- [ ] Nothing survives sign-out, and a late answer after it changes nothing.
- [ ] Existing tests unchanged. Tests wait on conditions, not sleeps. A full `scripts/ios-test.sh` passes; say how long it took.

## After merge (Peter)
In `docs/checklists/after-merge.md` (orchestrator).

## Tests this task may change or remove
None. A test that lists the exact URL of removing a pick may gain `?alerts=off`; list it if so.

## Invariants
- CFI-2: no Spotify call or wording. CFI-3: works against a server without `alerts`. CFI-7: nothing on by default; only a press
  opts in. CFI-5: nothing of one account shows to the next.

## Changes
- Fix round 1 (`work/reports/CF-B42c-test.md`, `work/reports/CF-B42c-review.md`): the reload bug as the review words it (a revision and a
  `settled` record per artist, covering bells, adds and removes; genres stay as they are), the `defer` blocks clearing only
  their own session's mark, and the three cheap notes: held picks show alerts on after onboarding's switch succeeds; the prompt says
  "There's no email address on your account." above the address field; one `.onChange` per Settings field only if it is as small as
  the review says. Add the tests the review lists. The tester's tests pass unchanged. The implementer's deviations (a
  dialog for a failed bell, the prompt under the list) are accepted.
