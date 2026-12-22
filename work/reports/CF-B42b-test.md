# CF-B42b test report
Status: PASS
Checks: scripts/test.sh: 1086 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

Done when (the site has no test runner: "reading" means typecheck, build and the code path, not run in a browser):
- Bell per pick, toggles, rolls back with a message: reading `picks-editor.tsx` (toggleAlert); 409 has its own
  alert-limit text. The route it calls is proven by TestPickBellThroughSubscribedArtistsRoute (new)
- One switch, off by default, nothing sent when off: reading `welcome.tsx` (PicksStep.finish); server half by
  TestPickAlertRoutes
- Prompt only with both channels off, every way out works: reading `alert-prompt.tsx`. Email on, 409 with a link,
  "Not now" and request failed each lead somewhere. The 409: email_prefs_test.go
- Every removal sends `?alerts=off`: reading; `removeArtist` is the only DELETE of a pick in `web/src`
- Keyboard, names, 320 px: reading; native buttons, labelled switch, chips wrap. Look goes to after-merge.md
- internal/concerts on an empty database: `statsTestPool` already calls db.Migrate at HEAD (reading);
  not run in isolation (the full run starts empty, but its packages share the database)

Tests added:
- internal/http/pick_bell_route_test.go: the literal `tm:<id>` path turns the bell on and off as GET /picks
  reports it, and another account's bell for the same pick does not change
Failures: none

Beyond the brief:
1. `tm%3A` claim: CONFIRMED for the site, serious, needs its own task. Checked with a temporary test through
   chi and the database (removed).
   - Server: chi 5.5.0 routes on RawPath and the handler does not decode, so POST `.../tm%3AX` answers 204 and
     stores the ID `tm%3AX`. GET /picks then shows no alert.
   - Site, affected: card bells (`use-concerts.ts` toggleSubscribed) and `/subscribe` (subscribe and unsubscribe),
     for any `tm:` ID. Spotify IDs contain nothing to encode and are unaffected.
   - The reverse is worse, and this task makes it easy to reach: with a real `tm:X` alert (Settings bell,
     onboarding switch, iOS), turning it off on a card or `/subscribe` answers 204 and deletes nothing. The bell
     looks off, but the alert stays on. Settings can still turn it off.
   - iOS, not affected: `APIClient.subscribe/unsubscribe` put the raw ID through `appendingPathComponent`, which
     keeps the colon. Checked by reading plus a macOS Foundation snippet, not on a simulator. The app will list
     bad rows the site stored.
   - Fixing the two site files stops new bad rows; stored `tm%3A...` rows need a repair too.
2. Low: in onboarding, pressing Continue while another pick is still being added can leave that pick without an
   alert, because "all current picks" is read before it lands. By reading.
3. Low: the feed's onboarding failure notice is in history state, so a reload shows it again until dismissed.
Notes: none
