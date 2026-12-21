# Stories in this run

A snapshot of each story on Launch Control, taken 2026-12-21 (CF-B39, CF-B40 and CF-B42 to
CF-B46 were last read 2026-12-15). Read the live
page too when you start a story: if Peter has edited it since, the board wins. Seq is the board's
order; `work/PLAN.md` is the order this run uses.

## CF-B38: Let people ask for an invite from the website and the app

Board: https://www.notion.so/438074d920fe818b8cc2e61c63079ca8 · Estimate M · Seq 137

**Done when:** POST /api/invite-requests (public, its own per-IP limiter, capped body, validated address) keeps one pending row per lowercased address and always answers 202, whether or not the address already has an account, a request or an invite; it sends no email. /admin lists pending requests oldest first and can approve one (mints a single-use ordinary invite, emails the person a link to /login?invite=CODE plus the code itself, marks the row) or dismiss it; a failed send leaves the request pending and says so. The web 'Create an account' tab and the iOS one show 'No code? Ask for an invite' whenever invite_required is true, then a confirmation that sets expectations. The janitor prunes old requests, and the privacy policy says what is kept and for how long. Tests cover a duplicate, an address that already has an account, the rate limit, a non-admin approving, approving twice, a failed send, and the gate being off.

**Notes and traps:** Why: the app has been on the App Store since 2026-11-30, new accounts need a code, and nothing tells a stranger how to get one. docs/admission-policy.md rejected a waitlist because SES was in the sandbox; it has had production access since 2026-11-14, so update that section. The gate stays on: opening it is Peter's call. Approval is by hand, no auto-admission, and never a Spotify invite.

Traps: always-202 is the rule /api/auth/email/start already follows, so the form can't be used to test who has an account. Approving twice (double click, retry) must not mint two codes. The admin surface stays web-only: nothing about requests in /api/me/*, /api/auth/me or site-info. Never log a requested address. Since #126 and #127 (2026-12-21 note) the app claims /login links that carry an invite and fills in the code, so the approval email's /login?invite=CODE link opens the app where it is installed; still print the code in the email for anyone who reads it on another device. Planned for the agent loop (loop/post-launch).

## CF-B39: Link the website to the App Store and stop describing it as Spotify-only

Board: https://www.notion.so/438074d920fe811198c0cefa1a3dfaae · Estimate S · Seq 138

**Done when:** The login page and the app-callback page link to the App Store listing (id 6838972709), and index.html carries the apple-itunes-app smart banner tag. A test fails if the web's ID differs from CF_APP_STORE_APP_ID in ios/project.yml. The description, Open Graph and Twitter text in index.html, the description in site.webmanifest and the signed-out discover copy describe picking artists and genres, and no longer say the feed is built from Spotify listening. After deploy: the banner shows in Safari on an iPhone.

**Notes and traps:** Checked 2026-12-15: web/ has no App Store link anywhere, and index.html and site.webmanifest still say the feed is built 'from your Spotify listening', which only the five Spotify accounts can use. Use a plain text link or Apple's own badge artwork under its guidelines, never a redrawn badge. Don't imply a Spotify partnership. If the og.png artwork itself names Spotify, flag it for Peter rather than redrawing it.

## CF-B40: Remove Songkick as a concert source

Board: https://www.notion.so/438074d920fe815984afe226e2d1cffb · Estimate M · Seq 139

**Done when:** No code path calls Songkick: its client, per-scan gate, rate source and caps, config variables, fallback tier and log fields are gone, and the fallback goes straight to MusicBrainz and JSON-LD. Links already stored with source songkick still show their label on web, iOS and in email, and still sort where they do today. A migration deletes the songkick rows from rate_ledger and rate_ledger_account. .env.example, set-secrets.sh, the privacy and terms pages, CLAUDE.md and design.md match. A deploy with SONGKICK_API_KEY still in Parameter Store starts normally. Tests cover a stored songkick link and a small-artist fallback with no Songkick tier.

**Notes and traps:** The code half of CF-06. Every production request has answered 401 since at least 2026-11-25, and Songkick is reported to have stopped approving API keys (2026-12-15). Check songkick.com/developer first: if keys are being issued again, block and ask Peter.

Follow Bandsintown's removal (migration 0015) and CLAUDE.md's 'Retiring a source does not retire its stored links'. Traps: Reservations.PrimaryExhausted and the fallback summary were shaped around Songkick (CF-B30, CF-B34), so tests that only pin Songkick's behaviour go with it; the brief must name each one, so it isn't mistaken for weakening a test. iOS builds on phones still decode 'songkick', so keep it in the iOS model. Afterwards Peter deletes /concertfinder/SONGKICK_API_KEY, and CF-06 is only the Ticketmaster key.

## CF-B41: Prepare the iOS 1.2.0 release

Board: https://www.notion.so/438074d920fe818ea909e43e27aefc66 · Estimate S · Seq 140 · Blocked by CF-B38

**Done when:** ios/project.yml says version 1.2.0. docs/store-copy.md has What's New text covering what changed since 1.1.0, whats_new is in STORE_COPY_FIELDS, the description says new accounts need an invite during early access and how to ask for one, and the review notes match. scripts/release/check-release-ready.sh and scripts/ios-test.sh pass. docs/checklists/after-merge.md lists the release steps in order: merge and deploy the server, sign in to the review account, archive, upload, submit, release.

**Notes and traps:** Updated 2026-12-21: this was 'Prepare the iOS 1.0.1 release'. Main moved on after it was filed: 1.1.0 (build 4, 5064a60, #126-#129) already carries the sign-in fixes (CF-44, CF-B33, CF-B37) and invite links that fill in the code. What 1.2.0 adds is CF-B38's 'ask for an invite' in the app, which is how a stranger who downloads it gets in. If 1.1.0 is still in review when this is ready, 1.2.0 waits for it.

Traps: archive.sh bumps the build number itself and never touches MARKETING_VERSION. A deleted review account locks the reviewer out: confirm it signs in, and if not re-seed with 'server -seed-review-account'. Building with Xcode 27 also closes CF-B32. Archiving, signing, upload and submission are Peter's. Planned for the agent loop (loop/post-launch).

## CF-B42: Offer alerts when someone picks an artist

Board: https://www.notion.so/438074d920fe81de8bd8cf115cf57dc1 · Estimate M · Seq 141

**Done when:** Picking an artist on web and iOS offers an alert for that artist in the same place, and onboarding offers alerts for all picks with one switch. Turning it on subscribes those artists (the same tm: IDs the bell uses); if neither push nor instant email is on, it leads to turning one on, and iOS asks for notification permission only then. Nothing is on by default. The picks list shows which picks have alerts. What happens to the alert when a pick is removed is decided, written down and tested. Turning alerts on does not send notifications for shows that were already in the person's feed. Tests cover a picked artist with and without alerts when a new show appears, the first scan after turning alerts on, and the subscription cap.

**Notes and traps:** Today enqueueNotifications looks only at user_subscribed_artists, and neither onboarding nor the picks screens mention alerts, while the App Store text promises one when an artist you follow adds a date.

Main trap: the candidates are every future show by a subscribed artist that isn't in the sent ledger. Subscribing 30 picks at once would therefore announce every show already listed. Decide how those are marked as known (per channel: the ledger is keyed by channel) and test it. Others: maxSubscribedArtists is 500. Push is asked for in context and never required (Guideline 4.5.4). API changes are additive.

## CF-B43: Show when a concert is canceled, postponed or rescheduled

Board: https://www.notion.so/438074d920fe818b8792f9378aeba9b7 · Estimate M · Seq 142

**Done when:** Ticketmaster's dates.status.code is decoded and carried as an additive status on feed and saved concerts, omitted when normal. Web, iOS and email say Canceled, Postponed or Rescheduled on the card, and a canceled show stops offering tickets as its main action. A canceled show is never announced as new in a digest, email alert or push. Someone who saved a show gets one notice, on the channels they already opted into, when it becomes canceled or postponed, and never a second for the same change. Tests cover each status, an unknown status (treated as normal), and a saved show that changes.

**Notes and traps:** The client doesn't decode status at all today. Check Ticketmaster's Discovery API docs for the values, and accept both 'canceled' and 'cancelled'.

Traps: status is event-source data, so it may live in the shared concerts row (CF-28), but it must never enter DedupKey or EventKey. A rescheduled show has a new local date, so a new dedup_key: the old save points at a row no scan updates. Decide what the person who saved it sees. A show missing from search results is not a cancellation: a capped or failed scan looks the same. user_digest_sent is keyed (user, dedup_key, channel), so a notice reusing the show's key is swallowed by the original alert's row. A saved show is refreshed only when some scan returns it.

## CF-B44: Tell people when tickets go on sale

Board: https://www.notion.so/438074d920fe81259f2dd1ea98beebf9 · Estimate L · Seq 143 · Blocked by CF-B43

**Done when:** The public on-sale time and named presale windows from Ticketmaster are stored with the show, and web and iOS show the next one on the card and detail until it passes. People get one reminder before the public on-sale, per show and channel, for shows they saved and artists they get alerts for, on the channels they already opted into. A show already on sale gets none, a moved on-sale time moves the reminder, and a canceled show gets none. Tests with an injected clock cover each case, a restart between scheduling and sending, and the venue's time zone.

**Notes and traps:** Needs CF-B43's decoding. The Discovery API puts these under sales.public and sales.presales; nothing reads them today. Confirm the fields, and what a to-be-announced on-sale looks like, in its docs.

Traps: times are UTC instants; show them in the venue's time zone (dates.timezone), not the server's or the phone's. Never collect or show presale codes. The periodic jobs run daily, so a reminder needs something finer (an hourly sweep, or river's ScheduledAt) that survives a redeploy and can't send twice. It needs its own ledger key, as in CF-B43. Don't add an opt-in that is on by default. The lead time is a setting.

## CF-B45: Share a show

Board: https://www.notion.so/438074d920fe81a08adecb414d1fa042 · Estimate M · Seq 144

**Done when:** Every show on web and iOS has a Share action that gives a concertfinder.app link. The link opens a public page, rendered by the server, with the show's date, venue, artists, ticket links, Ticketmaster attribution, Open Graph tags, and a way to get the app or ask for an invite. It works signed out, answers 404 with a friendly page for an unknown or past show, is rate-limited and is not indexed. Nothing in the link or on the page identifies who shared it or comes from Spotify. Tests cover escaping, an unknown key, a past show, a multi-artist bill and the Open Graph tags.

**Notes and traps:** Traps: event_key is a hash computed at assembly time and isn't a column; concerts holds one row per artist under dedup_key. The page therefore needs a stored, backfilled event_key or a link by dedup_key: decide it in a spec. Read only the shared concerts row, which has held event-source data alone since CF-28, and join no user table. Register the route before the SPA catch-all, which answers unknown paths with index.html. iOS uses ShareLink; web uses navigator.share with copy-link as the fallback. iOS caches the app-site-association file, so opening shared links inside the app is out of scope unless the spec says otherwise. The janitor prunes shows a week after they happen.

## CF-B46: Add an iOS widget for the next saved show

Board: https://www.notion.so/438074d920fe81629814c6b39a1d679e · Estimate L · Seq 145

**Done when:** Small and medium Home Screen widgets and a Lock Screen widget show the next saved show (artist, venue, date, days to go), with empty and signed-out states; a tap opens that show. They update when the app saves, unsaves or refreshes. Signing out, an expired session and deleting the account clear what the widget can see. Tests cover choosing the next upcoming show, skipping past and canceled ones, and clearing on sign-out. scripts/ios-test.sh builds the extension. release.conf's BUNDLES and REQUIRED_ENTITLEMENTS cover it, and docs/checklists/after-merge.md lists what Peter registers in the developer portal.

**Notes and traps:** The app's first extension and first App Group, so the portal needs a widget App ID and the group before anything can be signed: Peter's step. Until then the app must run normally when the group container is missing.

Traps: the widget reads a small file the app writes; it makes no network calls and never holds the session token. Leave out the 'why it's here' line, which is derived from Spotify for Spotify users. App Group UserDefaults is a required-reason API, so the extension may need its own privacy manifest, and no comment in one may contain a double hyphen (CF-43). Simulator tests run unsigned, so they can't prove the App Group works: a device check goes in after-merge.

## CF-B47: Let an account follow more than one city

Board: https://www.notion.so/438074d920fe81cab3e9ef95ff3a7fa3 · Estimate XL · Seq 146

**Done when:** An account can keep a home city and up to two more, each with its own radius, on web and iOS. The feed covers all of them with a way to see one at a time, and a show in range of two cities appears once. Nightly scans, digests and alerts cover every city. Existing accounts keep exactly the city they have, and an iOS build that only knows GET and PUT /api/me/location keeps working against the home city. No Ticketmaster cap is raised; a scan that runs out ends as incomplete with a retry time, never as an empty feed. Tests cover each of these.

**Notes and traps:** The largest story here: write the spec first, then split it. Touches user_locations (one row per user), user_concert_snapshots (per location_key), FanoutScanConcerts, the digest's location lookup, RecordLocationVisit's daily cap, and river's one-scan-per-(user, location) rule.

Traps: PruneStaleSnapshots keeps only current locations, so a second city's snapshot is deleted nightly unless it is taught about them. Cost: each extra city is one more events call per artist; resolution is shared. For someone with 30 picks that is cheap. For a Spotify user it is about 200 more calls against the 700-a-day per-user cap (raised in #125 to cover a cold scan of 400 plus one same-day location change), so a third city does not fit. If extra cities can't fit for Spotify accounts, limit them to accounts without Spotify and say so under 'Needs Peter'. Never raise a cap. Planned for the agent loop (loop/post-launch).

## CF-B48: Prepare the iOS 1.3.0 release

Board: https://www.notion.so/438074d920fe8189a496f5349176670e · Estimate S · Seq 147 · Blocked by CF-B41 to CF-B47

**Done when:** ios/project.yml says version 1.3.0. What's New, the description and the review notes cover what shipped since 1.2.0 and promise nothing that didn't. The privacy manifest and the App Privacy answers in docs/public-path.md section 6.3 match what the app now stores. scripts/release/check-release-ready.sh and scripts/ios-test.sh pass. docs/checklists/after-merge.md lists the release steps in order, including which screenshots to retake and the developer-portal steps CF-B46 needs before archiving.

**Notes and traps:** Updated 2026-12-21: this was 'Prepare the iOS 1.1.0 release'; 1.1.0 is taken by the invite-link release on main (#129).

Runs last, and covers only the stories that finished: a blocked feature is left out of the copy. If CF-B46 is done, archiving fails until Peter has registered the App Group and the widget's App ID, so that comes first in the checklist. ScreenshotUITests captures the store screenshots. Archiving, upload, privacy answers in App Store Connect and submission are Peter's. Planned for the agent loop (loop/post-launch).
