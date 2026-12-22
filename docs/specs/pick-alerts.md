# Alerts for picks (CF-B42)

Decision: `docs/decisions/0001-what-an-alert-already-knows.md`. "Alert" is the bell: a row in
`user_subscribed_artists`. For a pick its ID is `tm:<attraction_id>`, the ID the feed's acts carry.

## Tables (migration 0036)

```
user_alert_known     (user_id UUID FK users ON DELETE CASCADE, dedup_key TEXT, channel TEXT CHECK (email|push),
                      created_at TIMESTAMPTZ DEFAULT now(), PK (user_id, dedup_key, channel))
user_alert_baselines (user_id UUID, artist_id TEXT, location_key TEXT, created_at TIMESTAMPTZ DEFAULT now(),
                      PK (user_id, artist_id, location_key),
                      FK (user_id, artist_id) -> user_subscribed_artists ON DELETE CASCADE)
```

user_concert_snapshots gains failed_artists TEXT[] NOT NULL DEFAULT '{}': see "Covered" below.

The migration writes a baseline for every existing subscription at every location its owner has a
snapshot for, so people who already use the bell miss nothing at the deploy.

## Covered

A baseline says an artist's shows at a place were searched in full, so it is written only for an artist a scan
**covered**:

- the scan was complete, and
- the artist was one of its search targets, and its Ticketmaster lookup neither failed nor came back partial.
  `concerts.Search` reports the target IDs that did; the scan is still complete (marking it incomplete would cause
  a rescan loop) and the IDs are stored in the snapshot's `failed_artists`; or
- the artist is not a target and not a current pick, and has an act in what the scan found. That is an artist
  seen only through a genre listing. Shows that appear later as the listing's horizon moves are new to that
  feed, so they are announced.

A failed lookup includes the Ticketmaster client's own timeout. Only the scan's own deadline or cancellation is not a
failure of that artist: it already makes the scan incomplete.

An act alone never covers a **current pick**: genre listings give acts the same `tm:` IDs but stop at a horizon, and
a pick made while a scan runs is in what it found without having been searched.

## Turning an alert on

Both ways below run one shared database function, in one transaction per artist set: insert the
subscription (the cap and rename rules of `SubscribeArtist` unchanged), and for a **new** subscription
write the baseline from what the person already has. For each of their snapshots with `complete = true`:

- always: if the snapshot's `artist_refs` hold this artist ID, note those shows as known on both channels;
- write the baseline if the ID is not in `failed_artists`, and either it is a current pick made more than
  `ScanBudget` (5 minutes) before the snapshot's `computed_at`, or it is not a current pick and `artist_refs`
  hold it;
- else write no baseline. The next scan that covers the artist does it.

A repeat call for an artist already subscribed changes neither table.

## Scan

`enqueueNotifications` runs for every user with subscriptions, whatever is opted in. For each future show by
a subscribed artist, and each channel:

- the channel is off, or the artist has no baseline here: note the show as known on that channel;
- otherwise it is a candidate: announce it if it is in neither the sent ledger nor the known table for that
  channel.

Then write baselines at this location for the subscribed artists the scan covered (above), before queueing any
job. If that write fails, nothing is queued. Whether an artist is a current pick is read in the same statement
as the write.

Email is on when `instant_notify_opt_in` is set and there is an address; push when `push_opt_in` is. A
failure to read or write either table announces nothing for that scan and logs the user's ID: a
missed alert is milder than thirty wrong ones.

With show status (CF-B43): a canceled show is never announced. While the channel is off or the artist has no baseline
it is noted as known like any other, because the person could see it. Otherwise it is neither announced nor
noted, so it is announced if it comes back. A show Ticketmaster moved to another day has a new key, and the new
date is news: it may be announced, labelled "Rescheduled". A replaced row (`superseded_by`) is never
announced: the sending workers drop it.

With extra cities (CF-B47): each city is its own place with its own baselines, so a new city's first complete scan
announces nothing. The sending workers keep their final unsent check inside the send lock, unchanged.

Adding a **new** pick deletes any baseline held for its `tm:` ID, because the artist is about to be searched
in full for the first time.

## Routes (all under `/api/me`, session and CSRF as their neighbours)

- `GET /picks`: each pick gains `"alerts": true|false`. So does the pick `POST /picks` returns.
- `POST /subscribed-artists/{id}`, `DELETE` likewise: unchanged. Used for one pick's alert.
  The ID is decoded once, so `tm:X` and `tm%3AX` name the same artist (CF-B42d).
- `POST /picks/alerts` `{"enabled": true}`: turns alerts on for every current pick.
  200 `{"alerts": <how many picks now have alerts>}`. All or nothing: if the 500 cap would be passed,
  409 and nothing changes. `{"enabled": false}` turns them all off. A missing `enabled` is a 400.
- `DELETE /picks/{attractionID}?alerts=off`: removes the pick and its alert together. Without the parameter
  it behaves as today, so builds already on phones keep their meaning (CFI-3).

**Removing a pick turns its alert off.** Without the pick nothing searches for that artist, so a bell left
on would promise alerts that cannot come. The site and the new app always send `?alerts=off`.

## Janitor

`user_alert_known` rows go when their `dedup_key` is no longer in `concerts` (pruned a week after the show).
`user_digest_sent` rows older than 180 days now go only when the show is also gone from `concerts`: before
this, a show listed more than 180 days ahead was announced a second time.

## Site and app

- **Picks list** (Settings): each picked artist has a bell, on or off, beside its remove button. Label
  "Alerts for <name>". Under the list: "Turn on a bell to hear when that artist adds a show near you."
- **Onboarding**, picks step: one switch under the artists, off by default, shown once at least one artist is
  picked: "Alert me when my artists add a show near me". Continue applies it to all picks made. If that
  fails the person still goes on to their feed, with "Alerts couldn't be turned on. You can try again in
  Settings." No bells on this step.
- **Nowhere to send it.** After any alert is turned on, if neither push nor email alerts are on: "Alerts are
  on for <name>. How should we tell you?" (onboarding: "for your artists"). Shown in place, once per
  visit to the screen, with "Not now".
  - Site: "Email me" sets `instant_notify_opt_in`. With no address (409 `email_required`), it links to adding one
    in Settings. A line says push is available in the iPhone app.
  - App: "Notifications" asks iOS for permission, here and not before, then sets `push_opt_in`; "Email" as on
    the site. If iOS says no: "Notifications are off for ConcertFinder in iOS Settings." with a button to
    open them, and email still offered.
  - Turning it down leaves the alert on; the shows still reach the feed and, if on, the weekly email.
- Nothing is on by default, and nothing is preselected.
