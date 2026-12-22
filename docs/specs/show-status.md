# Canceled, postponed, rescheduled (CF-B43)

Decision: `docs/decisions/0002-notices-about-a-saved-show.md`.

## Source

Ticketmaster Discovery API v2, `dates.status.code`, documented values (read 2026-12-21): `onsale`, `offsale`,
`canceled`, `postponed`, `rescheduled`. Compare case-insensitively; also accept `cancelled`. Anything else, or
nothing, is normal. Not documented: whether search returns canceled events, and whether a rescheduled event
keeps its ID. The build must be right either way; Peter checks real events after merging.

## Status of a show

`status` is `"canceled"`, `"postponed"`, `"rescheduled"`, or absent (normal).

- `ticketmaster.Event` carries it, omitted when normal, so cached listings written before this decode as normal.
- When listings merge into one show, only Ticketmaster listings vote, and the most alive wins: normal, then
  rescheduled, postponed, canceled. (A canceled VIP package beside a live listing is not a canceled show.)
  Merging gives the same result in any order. Before voting, copies of the same event ID are reduced to the one
  Ticketmaster answered last: listings are cached apart, so one scan can hold two ages of one event.
- An `Act` carries its own row's status. The `Event` carries one only by the same rule over its acts, so one
  canceled show in a building doesn't cancel another there that night.
- It is never an input to `DedupKey` or `EventKey`.

## Tables (migration 0033)

```
concerts             + status TEXT, status_changed_at TIMESTAMPTZ, as_of TIMESTAMPTZ,
                     + tm_event_ids TEXT[] NOT NULL DEFAULT '{}' (GIN index), superseded_by TEXT
user_saved_concerts  + moved_from TEXT          -- the venue day first saved, "2006-01-02"
user_show_notices    (user_id UUID FK users ON DELETE CASCADE, dedup_key TEXT, kind TEXT, channel TEXT CHECK (email|push),
                      sent_at TIMESTAMPTZ DEFAULT now(), PK (user_id, dedup_key, kind, channel))
```

Every column is nullable or defaulted: the previous release keeps writing rows without them.

## Storing a scan

- `as_of` is when Ticketmaster answered: `concert_cache.fetched_at` for a cached listing, now for a fetched one. A
  merged show takes the newest of its Ticketmaster listings; one with none stores null.
- The upsert leaves the whole row alone when its `as_of` is newer than the incoming one. A null `as_of` is oldest.
- `status_changed_at` is set when the stored status changes to a non-null value, on insert too. Exception: over a
  row whose `as_of` is null, the status is stored but `status_changed_at` is left alone. We never knew the
  status before, so it is not news, and a deploy must not announce old cancellations.
- Every decoded event carries a serialized marker that its status was read. A cached listing without it (written
  before this release) does not vote and gives its row no `as_of`.
- An answer with no Ticketmaster listing (the fallback chain) says nothing about status: `status`,
  `status_changed_at`, `tm_event_ids`, `superseded_by` and `as_of` stay as stored, whatever its age.
- `tm_event_ids` holds the IDs merged into the row. Neither it nor `as_of` appears in any API response.
- **Moved show.** After the upsert, an incoming row X replaces a stored row Y when they share the artist
  (`Normalize` of the name; one festival ID covers many artists), every ID of Y is in X, Y has at least one, their
  venue days differ, and X's `as_of` is newer. Then, in one transaction: Y gets `superseded_by = X`; each save of Y
  becomes a save of X keeping `saved_at` and `artist_ref`, with `moved_from` set to Y's day unless it already has
  one. If X's status equals Y's, X takes Y's `status_changed_at` when that is earlier or null: moving is not a new
  postponement. If the person had X saved already, that save stays, gains `moved_from`, and Y's goes. Notice rows a saver holds for Y are copied to X only for the kind that is
  X's status now, so a show listed as postponed on both days gives one notice, and a second postponement
  after the move gives its own. A newer upsert
  of Y itself clears its `superseded_by`.
  Whether X is newer is checked again inside the transaction.
- Feed, digest, alerts and push skip rows with `superseded_by`. Saving or unsaving a replaced key acts on
  the row it points to.

## API (additive)

- Feed and saved: event and act gain `status`, omitted when normal.
- Saved only: event and act gain `rescheduled_from` (a venue day) when the save moved. Such a show with no status of
  its own reads `"rescheduled"`.
- The feed's in-process snapshot cache must not outlive a change: once a scan by anyone stores a new status or a
  replaced row, the next read of any feed holding that show has it.
- `GET /api/discover`: canceled shows are left out, judged on the newest copy of each event; others carry `status`.

## New-show announcements

A canceled show is dropped from the digest, the email alert and push, when choosing and again just before sending,
and is not recorded as sent. Postponed and rescheduled ones may be announced and are labelled.

## Notices

An hourly job on the wall clock (`jobs.HourlyAt`, like `DailyAt`) finds, for each person and channel, saved shows
whose status is canceled or postponed, `status_changed_at` later than `saved_at` and within 48 hours, still
upcoming, not superseded, on a channel that is on, with no ledger row for that kind. It queues one job per person
and channel (river uniqueness by args over non-terminal states). The job asks the same question again,
sends one message covering all of them, then writes the ledger for what landed, with the same rules as
`sendAndRecord` and `sendRound`.

- Email subject: "Canceled: <artist> on <Mon, Jan 2>"; several: "Changes to <n> shows you saved". Body: one entry
  per event with its label, day, venue and the event page link; for canceled, "Check your tickets with the
  seller about a refund."; for postponed, "No new date yet as far as we know. Tickets are usually still valid;
  check with the seller." Unsubscribe link and headers as every other email.
- Push: title "Canceled" or "Postponed", body "<artist> at <venue>, <Mon, Jan 2>". Several: "Changes to <n> shows you
  saved". It opens what an alert for that show opens today, using payload fields the shipped app knows.

## Janitor

`user_show_notices` rows go once their `dedup_key` is no longer in `concerts`.

## Site, app and email cards

- A label with the word, not color alone: "Canceled", "Postponed", "Rescheduled". With `rescheduled_from`:
  "Rescheduled from <Mar 4>". The event's label goes on the event. An act whose own status differs from the
  event's gets its own label, so one canceled act on a postponed or normal night is marked. The same when
  its `rescheduled_from` differs.
- Canceled: no ticket button; the link stays as plain text, "Event page". Postponed and rescheduled keep their buttons.
- An unknown status value shows nothing.
- App: adding a canceled show to the calendar is not offered.
