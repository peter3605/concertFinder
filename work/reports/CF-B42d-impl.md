# CF-B42d implementation report

Status: DONE
Summary: The subscribed-artists routes now decode the artist ID once, migration 0037 repairs rows stored as
`tm%3A...`, and onboarding can no longer run Continue and an artist change at the same time.

Files changed:
- internal/http/subscribed_artists.go (changed): `artistIDParam` decodes once (only when chi routed on RawPath), 400 on a bad escape
- migrations/0037_repair_encoded_pick_alerts.{up,down}.sql (new): copy to `tm:` rows, delete the encoded ones; down does nothing
- web/src/components/picks-editor.tsx (changed): reports artist changes in flight; can lock them
- web/src/pages/welcome.tsx (changed): Continue waits for artist changes and locks them while it saves
- internal/http/pick_bell_encoded_test.go, internal/db/encoded_alert_migration_test.go, internal/jobs/alerts_repair_test.go (new)

Done when:
- Encoded and literal spellings, both directions, other person untouched: TestPickBellWithEncodedArtistID
- Malformed escape stores nothing, 400: same test (refused by net/http before the router); the handler's own
  branch: TestArtistIDParamRefusesABadEscape
- 0037 on a 0036 database, run twice, baselines: TestEncodedPickAlertMigrationRepairsRows
- Repaired bell announces nothing, then the next new show: TestAlertRepairedBellAnnouncesOnlyWhatAppearsLater
  (runs the 0037 file, then `notifyAlerts`)
- Race closed, by reading: `run()` marks an artist change pending in the click handler, which disables Continue;
  while `finish` runs, `lockArtists` disables remove and Add and `run()` ignores artist changes. Not run in a browser.

Checks: scripts/test.sh: 1090 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: 0037 repair_encoded_pick_alerts: data only, no schema; the down file is comments only
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: `docs/conventions.md` not edited: the implementer role may not edit it.
Questions for the orchestrator: none. Please change "the next is 0037" to "the next is 0038" in `docs/conventions.md`.
