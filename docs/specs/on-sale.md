# When tickets go on sale (CF-B44)

Decisions: `docs/decisions/0002-notices-about-a-saved-show.md` (ledger), `docs/decisions/0004-on-sale-reminders.md`.

## Source

Ticketmaster Discovery API v2, event response, read from its documentation 2026-12-21:

- `sales.public.startDateTime` (string, sample `"2016-03-18T14:00:00Z"`), `sales.public.endDateTime`, `sales.public.startTBD`
  (boolean, "True if the public sale's date is to be determined").
- `sales.presales[]`: `name`, `description`, `url`, `startDateTime`, `endDateTime`. No sample has one.
- `dates.timezone` (string, sample `"America/New_York"`).

Not documented: what a to-be-announced on-sale looks like beyond `startTBD`, and any `startTBA`. So a public start is **unknown** when
`startTBD` or `startTBA` is true, the time is missing or does not parse as RFC 3339, or its year is before 2000 (a placeholder).
Unknown is stored as nothing: no line, no reminder. Peter checks real events after merging.

**Presale codes are never read.** `description` and `url` are not decoded. A name that contains "code" or "password" (any case) is
dropped and the presale is shown without a name. Names are trimmed and cut at 80 characters.

## What a show carries

`ticketmaster.Event` gains the public start, the presales (name, start, end) and the timezone, all omitted when empty, so a listing
cached earlier decodes as "unknown".

When listings merge into one show, the same rules as status: only Ticketmaster listings count, copies of one event ID are reduced to
the newest answer, and the result does not depend on order. Then:
- listings that are canceled are left out unless all are;
- public start = the earliest known; timezone = the one of the listing it came from (else of the first presale's);
- presales = the union without duplicates (same name, start and end), sorted by start, end, name; at most 10;
- a presale with no start, or starting at or after a known public start, is dropped.

## Storage (migration 0038, on `concerts`)

- `on_sale_at TIMESTAMPTZ`, nullable, with a partial index where it is not null: the public start, for the reminder's query.
- The body (`data`) carries `sales`, like it carries `status`:
  `{"public_start": "2027-01-09T15:00:00Z", "presales": [{"name": "Artist Presale", "start": "...", "end": "..."}], "timezone": "America/New_York"}`,
  every field optional, the whole object absent when there is no public start and no presale. Times are UTC instants.
- Both are written by an upsert with a Ticketmaster listing under the same newest-answer guard, so a moved on-sale moves and a withdrawn one
  goes. An answer from the fallback chain keeps what is stored, body included.
- The feed's cache (`ShowGeneration`) is bumped when an upsert changes the stored `sales` of an existing row that had some, or removes
  it; learning it for the first time does not count, or every scan after the deploy would empty the cache.
- It is never an input to `DedupKey` or `EventKey`.

## API (additive)

`Event` gains `sales` (the object above) in the feed, saved, cities feed and `GET /api/discover`. Merged over the event's acts by the rules
above (canceled acts left out unless all are). Acts do not carry it. The server sends what is stored, past times
included: a cached feed is read later than it was made, so clients decide what is next.

## Site and app: the next one

One line on the card and in the detail, for the earliest start later than now among the public start and the presales; on a tie, the
public one. It goes away when that moment passes, and the next one takes its place.

- Public: "On sale Fri, Jan 9, 10:00 AM EST". Presale: "Artist Presale: Thu, Jan 8, 10:00 AM EST"; without a name, "Presale: ...".
- The time is in the show's `timezone`, never the phone's, with its short name. With no timezone, or one the device does not know: UTC,
  labelled "UTC". Same year: no year; another year: add it.
- Nothing for a canceled or postponed event. The ticket button is unchanged.
- The app's label comes from the list that owns the event, like its links; "now" is injectable in tests.

## Reminders

**One reminder before the public on-sale, per show and channel.** Setting `ON_SALE_REMINDER_HOURS`: how long before, 1 to 168.
**Unset or 0: no reminders are sent** (CFI-11). Anything else invalid stops startup with a clear message, as neighbours do.

**Who:** a person, on a channel whose alert switch is on (`instant_notify_opt_in` with an address; `push_opt_in`), when either
- they saved the show, or
- the show is in one of their current snapshots (home, plus extra cities if they may have them) under an artist they have an alert for.

**Which shows:** `on_sale_at` later than now and at most the lead time away; not canceled or postponed; not replaced; still upcoming.

**Once:** the ledger is `user_show_notices` with kind `on_sale`. A person who has an `on_sale` row on that channel for any row with the same
`event_key` gets no second one, so two acts of one bill are one reminder. A row that was replaced (`superseded_by`) counts for its old night
only towards shows sharing a Ticketmaster event ID with it: another show booked into that night gets its own reminder. When the on-sale time moves before the reminder went out, the
reminder moves with it; after it went out there is no second one. When a show moves to another day (`MoveSaves`), everyone's `on_sale`
rows are copied to the new key, saver or not, by the same rule. A send records the key each show has at that moment too, so a move
that lands during the send does not cause a second one.

**How:** the hourly sweep that already asks who is owed a status notice asks this question too and queues one job per person and
channel (its own args, unique over non-terminal states). The job asks again, sends one message for everything owed, and records what
landed, after the send, with the same functions. No state is kept in between: a restart, a failed send or a missed hour is made up by the
next sweep, as long as the on-sale is still ahead. Time comes from an injected clock.

- **Email**, one show: subject "On sale Fri, Jan 9: <acts>"; several: "<n> shows go on sale soon". One entry per event: acts,
  day and place, "Tickets go on sale Fri, Jan 9, 10:00 AM EST", and a link, "Event page". Footnote: "You get this because alerts are on and you
  saved the show or get alerts for the artist." Unsubscribe link and headers as every email.
- **Push**, one show: title "On sale soon", body "<artist> at <venue>: Fri, Jan 9, 10:00 AM EST". Several: "<n> shows go on sale soon" and the
  names. Same payload fields as a status notice, so a tap opens the first show.
- Only the public on-sale is announced, never a presale.
- The sentence by the alert switches on both clients says that alerts include these reminders.

## Tasks

- **CF-B44a, server:** decoding, merging, storage, `sales` in the API, fixtures.
- **CF-B44b, server:** reminders, email, push, the setting.
- **CF-B44c, site. CF-B44d, app:** the line, the alert switches' words.
