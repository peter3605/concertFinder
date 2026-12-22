# CF-B42d test report

Status: PASS
Checks: scripts/test.sh: 1095 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed

Done when:
- Encoded POST stores `tm:X`, GET /picks shows it on, encoded DELETE turns off a literal one, literal still works,
  another person untouched: proven by TestPickBellWithEncodedArtistID (real HTTP server and router, both hex cases).
- Malformed escape is a 400 and stores nothing: proven by the same test. net/http refuses it before the router, so
  the handler's own 400 cannot be reached over HTTP; TestArtistIDParamRefusesABadEscape covers only the decoder's error.
- 0037 repairs rows: proven by TestEncodedPickAlertMigrationRepairsRows (alone, twin, lower case, Spotify, baselines,
  a second person, run again, down then up). It inserts the rows after all migrations ran and then runs the 0037 file;
  that equals a 0036 database because 0037 changes no schema.
- A repaired bell announces nothing at its first complete scan, then its next new show: proven by
  TestAlertRepairedBellAnnouncesOnlyWhatAppearsLater (the 0037 file, then `notifyAlerts`; it checks the jobs queued).
- Race closed: checked by reading web/src/components/picks-editor.tsx and web/src/pages/welcome.tsx, plus the
  typecheck and build. Not tested or run in a browser: the site has no test runner. Every artist change goes through
  `run()`, which reports busy before its request and until it ends, and that disables Continue. While `finish` saves,
  `lockArtists` disables Add and Remove and `run()` refuses artist changes.
- Full scripts/test.sh passes: yes, above.

Tests added:
- internal/http/pick_bell_encoded_edges_test.go: the length and empty checks use the decoded ID, on POST and DELETE.
- internal/db/encoded_alert_both_cases_test.go: `tm%3AX` and `tm%3aX` for one person fold into one row, earliest kept.

Failures:
- none

Beyond the brief:
- Trivial: the comment in `toggleAlert` (picks-editor.tsx) still says encoding the colon "would store an alert that
  matches nothing". That is no longer true.
Notes: none
