# CF-B42b: Alerts for picks: site

Story: https://www.notion.so/438074d920fe81de8bd8cf115cf57dc1 (part 2 of 3)
Depends on: CF-B42a (done)
Checks: scripts/test.sh

## Goal
On the site, a person can turn on an alert for an artist where they pick them, or for all their picks in one switch
during onboarding, and is then led to a way of receiving it.

## Context to read
- `docs/specs/pick-alerts.md`: "Routes" and "Site and app". The wording there is the copy to use.
- `web/src/components/picks-editor.tsx` (used by onboarding and Settings), `web/src/pages/welcome.tsx`,
  `web/src/pages/settings.tsx`, `web/src/pages/subscribe.tsx` (how the bell subscribes today).
- `web/src/lib/types.ts`, `web/src/lib/api.ts`, `web/src/lib/auth.tsx`.
- `docs/conventions.md` for site rules.

## What to build
- `ArtistPick` gains `alerts`. In Settings each picked artist has a bell toggle (`aria-pressed`, label "Alerts for
  <name>"), optimistic with rollback and a visible error, one change per artist at a time, using the existing
  `subscribed-artists` routes with `tm:<attraction_id>` and the artist's name. The 409 there means the alert
  limit, not the picks limit, and says so.
- Removing a pick always sends `?alerts=off`.
- Onboarding's picks step: no bells; the one switch from the spec, off by default, only once an artist is picked.
  Continue sends `POST /api/me/picks/alerts {"enabled": true}` only if the switch is on. A failure does not trap the
  person: they reach the feed and see the spec's message there.
- The "How should we tell you?" prompt from the spec, one component used by both places, shown only if neither
  `instant_notify_opt_in` nor `push_opt_in` is on. "Email me" uses `PUT /api/me/email-prefs`, updates the
  signed-in user held by the page, and handles 409 `email_required` with a link to add an address. In onboarding it
  comes after Continue and before the feed, with "Not now" going to the feed.
- Never set an opt-in without that press.
- A test fix from CF-B40: `statsTestPool` in `internal/concerts/fallback_stats_test.go` must call `db.Migrate`, as
  the other packages' pools do (`work/reports/CF-B42a-test.md`, Round 2). Without it the package can fail on an
  empty database.

## Out of scope
The app. Server behaviour. The `/subscribe` page and the bells on concert cards. Genre picks have no alerts.

## Done when
- [ ] Settings shows a bell per picked artist reflecting `alerts`, toggles it, and rolls back with a message on
  failure (by reading; the site has no test runner).
- [ ] Onboarding has one switch, off by default, and nothing is sent when it stays off.
- [ ] The prompt appears only when both channels are off, and every way out of it works: email on, no address,
  "Not now", request failed.
- [ ] Every pick removal sends `?alerts=off`.
- [ ] Controls work by keyboard and have accessible names; nothing overflows at 320 px (by reading).
- [ ] `go test` for `internal/concerts` passes on an empty database; a full `scripts/test.sh` passes, site build
  included.

## After merge (Peter)
Goes in `docs/checklists/after-merge.md` (orchestrator).

## Tests this task may change or remove
- `statsTestPool` as above. None removed.

## Invariants
- CFI-2: no Spotify call or wording for these accounts. CFI-3: no API change. CFI-7: no default on; only a press opts in.
