# CF-B42b review report

Verdict: PASS
Summary: The site does what the brief and `docs/specs/pick-alerts.md` ask: a bell per pick in Settings, one
switch in onboarding, one shared prompt, and `?alerts=off` on every removal. Rollback, the 409 meanings and the
ways out of the prompt are right by reading. One small race is worth fixing; no blockers.
I read the code and did not run the scripts again; the test report quotes a full passing run.

Findings:
- [Should fix] web/src/pages/welcome.tsx:245 (`finish`): Continue works while an artist is still being added. The
  server turns alerts on for the picks it holds at that moment, so a pick that lands later has no alert and nothing
  says so. The spec says Continue applies to all picks made. Adding can wait on a Ticketmaster lookup, so the window
  can be longer than a double tap. Fix: have `PicksEditor` report whether any artist change is in flight (for
  example `onBusyChange`, driven from `run()` for `a:` keys) and disable Continue while it is. Also stop artist
  adds and removes while `finish` is waiting, with a `disabled` prop on the editor.
- [Note] web/src/pages/concerts.tsx:54: the notice lives in history state, so a reload shows it again until it is
  dismissed. Harmless.
- [Note] web/src/components/picks-editor.tsx:237: the error shows above the whole list. With many picks on a phone,
  a failed bell low in the list can roll back with its message off screen. It has `role="alert"`, and removal
  already worked this way.
- [Note] web/src/components/alert-prompt.tsx:47: a 409 shows the "no address" line only if the page also thinks
  there is no address. If the two ever disagreed (a stale tab), pressing "Email me" would show nothing. I found no
  ordinary path to it.
- [Note] web/src/pages/welcome.tsx:276: while the prompt shows, the page heading is still "Who do you want to see?".
- [Note] web/src/components/picks-editor.tsx:300: answering the prompt in Settings removes the focused button, so
  keyboard focus falls back to the page.

Deviation checked: `statsTestPool` already calls `db.Migrate` in the committed code, so no change was needed.
Tests: the new Go test would fail if the literal `tm:` path stopped matching the pick, or if one person's bell
affected another's. No test was changed or removed.

Invariants checked:
- CFI-2: no Spotify call or wording added.
- CFI-3: no API change; `push_opt_in` and `alerts` are already sent by the server.
- CFI-5: the bell and `/picks/alerts` act on the session's user; the new test covers two accounts for the bell.
- CFI-6: nothing logged; the test uses no real address or token.
- CFI-7: the switch is off by default, and only the "Email me" press sets an opt-in.
- CFI-11: no new setting or migration.
All hold.

For the orchestrator:
- Ship CF-B42d in the same merge as this or before it. Until then, an alert turned on here looks off after a press
  on a card or `/subscribe`, but stays on. Not counted against this task, as instructed.
- `docs/checklists/after-merge.md` has no CF-B42 entry yet. It should cover the bells and prompt at 320 px, by
  keyboard, and on an account with no address.
- If the race is not fixed now, carry it into CF-B42d, which also touches the site.
