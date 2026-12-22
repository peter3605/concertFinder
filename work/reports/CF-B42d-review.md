# CF-B42d review report

Verdict: PASS
Summary: The routes decode the artist ID once, in one helper, and only when chi matched on the escaped path. 0037 is a small,
idempotent data repair, and the onboarding race is closed. No blockers, and one stale comment to fix.
I read the code and did not run the scripts again; the test report quotes a full passing run.

Findings:
- [Should fix] web/src/components/picks-editor.tsx:185 (`toggleAlert`): the comment says the server does not decode `%3A`, so
  encoding the whole ID "would store an alert that matches nothing". This change makes that false. Fix, comment only: "The
  colon stays literal, as in the app. The server reads `tm%3A` as the same artist (CF-B42d)."
- [Note] internal/http/subscribed_artists.go:44: a /subscribe tab left open across the deploy still lists the old ID `tm%3AX`
  and sends it as `tm%253AX`. Decoded once, that is `tm%3AX`, which 0037 has removed, so turning it off answers 204 while
  `tm:X` stays on. A reload shows the bell on, and it then turns off normally. Decoding twice would be worse; leave it.
- [Note] migrations/0037: if production is rolled back to the release before this one, card bells store `tm%3A` rows again,
  and 0037 does not run a second time after rolling forward. Its SQL is safe to run again by hand in that case.
- [Note] internal/http/pick_bell_encoded_test.go:148: the handler's own 400 for a bad escape is reachable only if the router
  hands it one; net/http refuses the request first. The test covers the helper's error, not the handler branch. The brief allows it.

Checked by reading:
- Literal colon: Go keeps no RawPath for it, so it is not decoded again. The routes in main.go have no path-rewriting middleware.
- 0037 runs in one transaction, after 0036 when both are pending. Baselines of encoded rows go by cascade, a `tm:` twin keeps
  its own, and nobody's subscription count grows. The next covering scan writes the repaired row's baseline.
- Race: `run()` reports busy before the request and clears it in `finally`, so a failed add releases Continue. While `finish`
  saves, both the buttons and `run()` refuse artist changes. Settings passes neither prop and is unchanged.

Invariants checked: CFI-3, CFI-5, CFI-6, CFI-7, CFI-10, CFI-11, CFI-12 all hold
For the orchestrator: `docs/specs/pick-alerts.md`, Routes, says `POST /subscribed-artists/{id}` is "unchanged". Add that `tm:X`
and `tm%3AX` name the same artist. No other document needs a change.
