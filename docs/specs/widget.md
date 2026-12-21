# Next saved show widget (CF-B46)

## What the app shares with the widget

One JSON file, `next-shows.json`, in the App Group container `group.com.concertfinder.ph`. Written atomically by the app
only; the widget only reads it. No session token, no artist ID, no reason line, nothing from the feed: saved shows only.

```
{ "version": 1, "written_at": <instant>, "spotify": <bool>,
  "shows": [ { "event_key", "title", "venue", "city", "date", "local_date", "status"? } ] }
```

- `shows`: up to 8 saved events, soonest first, whose venue day is today or later, leaving out canceled ones (an event
  canceled as a whole, by the CF-B43 rule). `title` is the act names as the Saved card shows them.
- `spotify`: whether the account has a Spotify identity (see "Spotify").
- Written after every successful Saved load, save, unsave and refresh. A save made in the feed re-reads Saved quietly:
  no spinner, no error shown, older answers ignored. Deleted on sign-out, an expired session and account
  deletion, before anything else in those paths can fail. Each write or delete asks WidgetKit to reload.
- No container (the App Group isn't granted, as on an unsigned build): every call is a no-op, logged once. The app
  works as before.

## Widget

`ConcertFinderWidget` extension, `com.concertfinder.ph.widget`. Families: `systemSmall`, `systemMedium`, `accessoryRectangular`.

- **Next show:** the first entry whose venue day is not before today, in the device's calendar. Title, venue, the venue
  day, and "Today", "Tomorrow" or "In <n> days", counted in calendar days. A postponed show says "Postponed" instead
  of the count.
- **Timeline:** one entry now and one at each of the next 7 local midnights, so the count and the choice move on without
  the app; then `.atEnd`.
- **Empty:** "No saved shows coming up". **Signed out or no file:** "Sign in to ConcertFinder to see your next saved show".
- **Tap:** a `concertfinder://` URL the app does not recognise is ignored. Opens that show in the app through the same path as a push tap (`pendingEventKey`), using `widgetURL`. Empty
  and signed-out states open the app.
- No network calls, no images, no reason line.

## Spotify

For an account with a Spotify identity, artist names come from Spotify, and the app attributes them wherever it shows
them. The medium widget then shows the full "Powered by" Spotify logo under the same rules as `SpotifyAttribution`. Small and
Lock Screen widgets have no room for it at its minimum size, so for those accounts they show the venue as the heading
and no artist name. Accounts without Spotify see artist names in every family. Peter may reverse this.

The logo may not be recoloured, so the medium layout with names and logo is used only when the widget renders in full
colour (`widgetRenderingMode == .fullColor`). Tinted or accented, a Spotify account gets the venue layout. The attribution
is the app's own `SpotifyAttribution`, shared by both targets, not a second copy.

The file is written only by the account it describes. One session gate, on the widget writer (`WidgetSharing`), holds
`isOpen` and a `generation`:

- It starts closed. Sign-in (`finishSignIn`, before the state becomes signed in) and `restore()` (both signed-in paths)
  open it. Nothing else does, a late `/me` answer included.
- Sign-out, an expired session and account deletion close it and bump the generation, synchronously, first.
- Saved reads, re-reads and saves record the generation before sending and send nothing while it is closed. Their answers,
  errors included, are applied to the Saved list and written to the file only under the same generation. The writer
  drops a stale generation or anything that arrives while closed.
- Among answers of one generation, an older one than the newest applied is dropped. The spinner belongs to the newest
  ordinary load and turns off on every way it ends.

## Build and release

- The extension uses the app's `MARKETING_VERSION` and `CURRENT_PROJECT_VERSION` settings, so the two cannot differ.
- Both the app and the extension declare the App Group entitlement. `release.conf`'s `BUNDLES` and `REQUIRED_ENTITLEMENTS`
  cover the extension.
- The extension has its own privacy manifest if it uses any required-reason API. No comment in a manifest may contain a
  double hyphen (CF-43).
