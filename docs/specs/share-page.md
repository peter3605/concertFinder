# Share a show (CF-B45)

## Link

`<SITE_BASE_URL>/shows/<event_key>`. Clients build it from the `event_key` they already have, so no API field is
added. It carries nothing about who shared it: no user, no parameters, no tracking.

**The shared title** is `event.name` if the client has one, else "Concert at <venue>". Never an artist: a client's
artist names are its owner's, and only the ones they follow. A button's own accessible name may use them.

## Stored with each show (migration 0034, on `concerts`)

- `event_key TEXT`, nullable, indexed. Written on every upsert from the existing `EventKey`. Rows without one are filled
  in Go when the server starts, in the background, in small batches (SQL can't reproduce `Normalize`). Each batch
  locks its rows in `dedup_key` order, as `UpsertConcerts` does; a failed batch gets 3 tries with a short,
  cancellable wait, then is logged and left for the next start. It never stops the server.
- `tm_lineup TEXT[]`, nullable: the attraction names of the Ticketmaster listings merged into the row, in
  Ticketmaster's order, seat packages dropped, no duplicates. Written with `tm_event_ids` and under the same rules (newest
  answer; a fallback-only answer, or one naming nobody, leaves it alone). In Go it is tagged `json:"-"`, so it enters neither `concerts.data` nor any
  API response. Cached listings already hold their lineup.

## Whose names

**The page never prints a stored row's artist name**, nor uses it to choose or order anything. For a Spotify user's
scan it is the profile's spelling (it stays, as part of `DedupKey`). The rows are also only the acts somebody's
scan matched, so listing them would hint at one person's taste.

- **Lineup:** the union of `tm_lineup` over the show's rows, rows taken by start, then `dedup_key`; duplicates dropped by
  `Normalize`; passed through `dropCombinedLead`. The page lists the first 12, then "and <n> more", counted from the
  full list. A name `Normalize` empties ("!!!") is a real name: compare such names as written.
- **Canceled rows:** when the show as a whole is not canceled, rows marked canceled are left out of everything on the page:
  lineup, title, time and links. The show's status is worked out first, from all rows.
- **Rows without a lineup** add nothing to the page either (title, time, links) when another row has one: they can only
  point at an act the page doesn't name. If no row has one, all are used.
- **Title:** the first of the rows' raw `EventName`s that does not equal a lineup name under `Normalize`, in the same row
  order. Not
  `titleWorthShowing`, which compares with whichever acts were matched.
- **Neither** a lineup nor a title: "Concert at <venue>".

## Finding the show

`GET` and `HEAD /shows/{event_key}`, with or without a trailing slash, registered before the SPA's catch-all:

1. Not 64 lowercase hex characters: 404, without a query.
2. Live rows in `concerts` (that key, no `superseded_by`). First drop a stale row: one whose `tm_event_ids` (at least one)
   each appear on a row with a newer `as_of`, either a sibling or the row a sibling was replaced by. Rows of one bill
   come from different people's scans, so one can still say "on sale" after another learned it was canceled or
   moved. Rows left: the page.
3. None left, but a replacement exists: 302 to the direct replacement's key, one step per request, even if that was
   replaced too. Never to the same key.
4. Else the event in discover's cached candidate set: the page. Such a link lives as long as the listing. The set carries
   each event's full lineup (`json:"-"`), not the four acts discover shows, and an index by event key built once when it
   is loaded.
5. Else, or if the show's day has passed by the feed's own rule: 404 with the friendly page.
   Accepted: that rule works per row, as in the feed, so on the evening itself an earlier matinee may already be gone.

An error reading either source is a 503 in plain text, never a 404. That includes discover's wait after a failed first
load, when it holds no set; `GET /api/discover` itself still answers 200 with an empty list.

Reads only `concerts` and that cached set. No user table, no Ticketmaster call, no session read, no cookie set.

The key is a plain hash of day, venue and city, so a stranger can test whether some scan has found a show. That says
nothing about who, and is accepted; the per-address limit slows it down.

## Page

HTML from `html/template` in the Go server; no script. Readable on a phone, light and dark.

- The show's own label, if any ("Canceled", "Postponed", "Rescheduled"), by the rule in `show-status.md`. Acts have none here.
- Title, lineup, the venue's day, venue, city. The time only when the lineup is one name and the stored time is on the
  venue's clock: the earliest start among the rows the page uses.
- Ticket links by priority; none for a canceled show, whose link reads "Event page" (named by its source when there are several). `rel="noopener noreferrer"`. Only `https`
  and `http` URLs are rendered.
- "Show details from Ticketmaster." when a lineup or a Ticketmaster link is shown.
- "ConcertFinder finds shows by the artists you pick." with "Get the iPhone app" (the App Store link the site uses) and
  "Ask for an invite", which opens `/login?ask=1`: the Create an account tab with the request form open (with invites
  off, just that tab). Not `invite=`, which the app claims.
- No genres, no reasons, no artist IDs, no Spotify name or mark.

Head: `<title>` and `og:title` are the title if there is one; else "<name> at <venue>", or "<first> and <n> more at <venue>";
else "Concert at <venue>". `og:description` "<Fri, Mar 4> · <City, ST>", with the label first when there is one; `og:url` the
canonical link; `og:type` website; the site's `og.png`; twitter card. `<meta name="robots" content="noindex">` and
`X-Robots-Tag: noindex`.

404 page: "This show isn't listed anymore", "It may have happened already.", and the same two ways in. Also noindex.

Headers: page `Cache-Control: public, max-age=300`; every other answer, the 429 included, `no-store`. Its own per-address limit, as strict as
discover's; over it, 429 in plain text.

## Share action

- Site: a share button on every card, feed, saved and discover: `navigator.share` with title and URL, else copy the link and
  say "Link copied". The button's accessible name is the card's own heading and the day. Closing the share sheet is not an error. If copying fails, show the link to copy by hand.
- App: `ShareLink` on the show's detail screen, and on cards by a context menu. The signed-out list has it too.
- Opening shared links inside the app is out of scope: the app-site-association file does not change.
