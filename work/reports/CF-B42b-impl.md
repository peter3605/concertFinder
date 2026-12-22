# CF-B42b implementation report

Status: DONE
Summary: Settings has a bell per picked artist; onboarding has one alerts switch; a shared
"How should we tell you?" prompt serves both. Picks removal sends `?alerts=off`.

Files changed:
- web/src/components/alert-prompt.tsx (new): the prompt
- web/src/components/picks-editor.tsx (changed): bells, hint, prompt, removal, slot for the switch
- web/src/pages/welcome.tsx (changed): switch, call on Continue, prompt before the feed
- web/src/pages/concerts.tsx (changed): shows the failure message onboarding passes on
- web/src/pages/settings.tsx (changed): bells on; anchor on the email row
- web/src/lib/types.ts (changed): ArtistPick.alerts, Me.push_opt_in, needsAlertChannel

Done when (site items by reading; typecheck and build pass):
- Bell reflects alerts, toggles, rolls back: toggleAlert in picks-editor.tsx
- One switch, off by default, nothing sent when off: PicksStep.finish
- Prompt only with both channels off; email on, 409, "Not now", failure: alert-prompt.tsx
- Every removal sends ?alerts=off: removeArtist, the only caller of DELETE /me/picks
- Keyboard and names, 320 px: native buttons and a labelled switch; chips wrap long names
- internal/concerts and full run: full scripts/test.sh, which starts from an empty database

Checks: scripts/test.sh: 1085 tests passed, 0 failed, 1 skipped, last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: statsTestPool already calls db.Migrate at HEAD, so no change was needed.
The pick bell sends "tm:" with a literal colon (see below).
Questions for the orchestrator: the concert-card bells (use-concerts.ts) and /subscribe encode the whole
ID, so "tm:X" goes as "tm%3AX". The server's router (chi 5.5.0) hands that through undecoded (checked with
a temporary test, removed), so those bells store an ID that matches no act and never alert picks accounts.
Out of scope here; it needs its own task (fix either the two site calls or the handler, plus stored rows).
