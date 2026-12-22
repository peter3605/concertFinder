# After merge: what only Peter can check or do

The loop builds and tests everything it can locally. These are the steps that need production, a
real device, real email, the Apple or Spotify account, or an AWS change. The orchestrator adds to
this file as stories finish; work through it after each merge.

Format: `- [ ] CF-NN: what to do or check, and what "good" looks like`.

## Already waiting, whatever the loop does

- [ ] CF-06: rotate the Ticketmaster key (steps on the board). Its Songkick half is the CF-B40 item below.
- [ ] Before 2027-01-07: review Spotify's updated Developer Terms and Policy, including the
  attribution components.
- [ ] CF-09: the Spotify dashboard lists only the people you chose.
- [ ] Invite gate: before opening it, measure a week of Ticketmaster use against the ceiling
  (`docs/admission-policy.md`, "When to open up", condition 2).
- [ ] CF-B28: the Gmail avatar for the notifications address.

## Before or at merge

- [ ] CF-B38: read the privacy page's new invite-request text (what is kept, 30 and 90 days, deletion).
  It is a draft until you have. The effective date is set to 2026-12-21 in `cmd/server/main.go`; have it
  changed if you merge much later.

## After deploy

- [ ] CF-B38: on concertfinder.app/login, Create an account, ask for an invite with an address of yours
  that has no account. Good: "Request received", and it appears on `/admin`. Approve it: the email
  arrives, its link opens the site with the code filled in, and the request leaves the list. Dismiss
  a second one: no email.
- [ ] CF-B38: look at the ask form and the `/admin` card in light and dark, and on a phone.

- [ ] CF-B39: open concertfinder.app in Safari on an iPhone. Good: Apple's banner for ConcertFinder at the
  top, and "Get the iPhone app" on the login page opens the listing. Private windows never show it. Also open
  `/app/auth/callback` in a browser: its list links to the App Store.
- [ ] CF-B39: optional. The picture in link previews (`web/public/og.png`) says "by the artists you already
  listen to". It doesn't name Spotify, so it was left alone; redraw it if you want it to say "pick".
- [ ] CF-B40: after the deploy that contains it, delete `/concertfinder/SONGKICK_API_KEY` from Parameter Store
  (and the two `RATE_CAP_SONGKICK_*` ones if they exist):
  `aws ssm delete-parameter --profile apps-admin --name /concertfinder/SONGKICK_API_KEY`. If apps-infra's
  Terraform declares it, remove it there instead. Good: the next deploy is green.
- [ ] CF-B40: in the first nightly scan's logs, "fallback summary" shows `attempted` above 0 and no Songkick
  field.

## iOS 1.2.0

In this order. If 1.1.0 is still in review, wait for it first.

- [ ] CF-B41: merge piece 1 (through CF-B41, `work/README.md` "After a run") and see the deploy go green.
  1.2.0's invite form needs the server to be live.
- [ ] CF-B41: sign in to the review account with the values in SSM. If it was deleted, re-seed it with
  `server -seed-review-account` and sign in again. A reviewer who can't sign in rejects the build.
- [ ] CF-B41: from `main`, run `scripts/release/archive.sh`. It raises the build number itself; the version is
  already 1.2.0. Building with Xcode 27 also closes CF-B32.
- [ ] CF-B41: upload, then in App Store Connect create 1.2.0 and paste What's New, Description and the review
  notes from `docs/store-copy.md`.
- [ ] CF-B41: submit, and release when approved.

- [ ] CF-B38: on a phone, Create an account, "No code? Ask for an invite". Good: "Request received".
  Approve it on `/admin`, open the link in the email on the phone: the app opens with the code filled in.

- [ ] CF-B43: look at one real event of each kind: canceled, postponed, rescheduled. Check that search returns it at
  all, what `dates.status.code` says, and whether a rescheduled event keeps its event ID, and
  whether a postponed event keeps its `localDate` (without one we skip it). Ticketmaster's docs
  don't say. Good: the card carries the label. If search leaves canceled events out, tell the next session:
  canceled shows would then vanish instead of being marked, and no notice would be sent.

- [ ] CF-B45: share a show from the site and paste the link into Messages. Good: a preview with the show's name and day,
  and the page opens signed out.

## iOS 1.3.0

Release steps, in this order (CF-B48). The server must be deployed first: 1.3.0 reads fields the server adds.
1. Merge through piece 3 (the end of the branch: the version and the widget are in it), and check the deploy (the share
   page and status labels on the site).
2. CF-B46: register the App Group `group.com.concertfinder.ph` on both App IDs and the
  widget's App ID `com.concertfinder.ph.widget` (developer portal), then run `scripts/release/verify-entitlements.sh`.
3. `scripts/release/archive.sh` (it raises the build number), then `scripts/release/verify-entitlements.sh --app` on the export:
   the App Group on the app and on `PlugIns/ConcertFinderWidget.appex`.
4. Screenshots: none have to change (the main screens look the same). Optional: add one of the widget. `ScreenshotUITests` captures
   the rest if you retake them.
5. App Store Connect: paste What's New, the description and the review notes from `docs/store-copy.md`. App Privacy answers are
   unchanged (`docs/public-path.md` §6.3, dated line).
6. Upload, install from TestFlight and run the checks below, then submit.

Checks on the TestFlight build:
- [ ] CF-B43: with 1.3.0 on a phone and push on, the next time a show you saved is canceled or postponed: one push, and
  tapping it opens that show with its label. Try one tap with the app
  fully closed too: it should open the show, not just the feed.
- [ ] CF-B45: in 1.3.0, long-press a show card: Share appears and gives a concertfinder.app/shows/ link. A tap still opens
  the show, and the bookmark and bell still toggle (the UI tests that cover them need a session and skip in the loop).
- [ ] CF-B42: on an account without Spotify, Settings, "Artists and genres": a bell by each artist. Turn one on with push and email alerts
  both off: "How should we tell you?" appears. "Notifications" brings up iOS's permission question, for the first time. Allow it: a
  switch in Settings is on. On a second try after refusing it in iOS Settings: the sentence and a button to iOS Settings.
- [ ] CF-B42: with no address on the account, "Email" asks for one; open the emailed link on the phone while that is waiting. Good: the
  address is confirmed and email alerts are on. Also look at bells and prompt with large text and with VoiceOver.
- [ ] CF-B42: a new account's picks step has one alerts switch, off, and no bells.
- [ ] CF-B44: a show whose tickets are not on sale yet says when, in the venue's time, on its card, under Saved and on its screen. Look once
  with 24-hour time on in iOS Settings (the line keeps AM and PM) and once with VoiceOver.
- [ ] CF-B47: on an account without Spotify, Location has "Other cities": add one. The feed then has a City menu (All, home, the city),
  each with its own shows; look at it once while the feed's notice after onboarding is showing. No simulator screen of this was looked at.
- [ ] CF-B47: choose that city in the app, remove it on the site, then pull to refresh in the app. Good: the menu goes to All, with shows.
- [ ] CF-B47: tap an alert for a show in the extra city with the app fully closed, and once more with the app open on Home. Good: the show
  opens both times, with no message that it is missing. On a Spotify account: no "Other cities" and no menu.
- [ ] CF-B46: on a phone with 1.3.0, add the small, medium and Lock Screen widgets. Good: the next saved show, the right day
  count, and a tap opens that show. Check the medium widget in dark and tinted mode (no Spotify logo when tinted). Sign out:
  the widgets say "Sign in".

- [ ] CF-B48: before submitting, read the changed privacy text, which is a draft: on the site (/privacy) the bullets on places, notices and
  artist alerts, "Your choices", "Third parties we contact", and what email is used for; in the app, Settings, Privacy, "What we store". Read the store text and review
  notes in `docs/store-copy.md` too. They mention on-sale reminders, so set `ON_SALE_REMINDER_HOURS` first (CF-B44 below).
- [ ] CF-B48: with a very large text size in iOS Settings, look at the feed's notification offer (a half-height sheet whose text grew). Good:
  all the words and both buttons can be reached.

## CF-B47 (site and server, any time after merge)

- [ ] Before or at merge: read the privacy sentence on the site (up to three places). It is a draft. The app's
  sentence (Settings, Privacy, "What we store") changes with 1.3.0.
- [ ] On a test account without Spotify, add two cities on the site. Good: "All" shows shows from every city with no
  duplicates, each city alone shows its own, removing one takes its shows away. The next weekly digest covers all three.

## CF-B42 (site, any time after piece 3)

- [ ] On an account without Spotify: Settings shows a bell by each picked artist; turning one on asks how to tell you if email alerts
  are off, and nothing is on until you press something. Look at it on a narrow phone and in dark mode.
- [ ] Create a new account: the picks step shows one alerts switch, off. With it on, Continue asks how to tell you, then the feed opens.
- [ ] The bell on a concert card and the one in Settings agree for the same artist, both ways (CF-B42d).
- [ ] The night after: no burst of alerts for shows that were already listed. The next newly added show gives one email.

## CF-B44 (on-sale times, after piece 3)

- [ ] After a nightly scan, compare three real events on Ticketmaster with their cards on the site: one with a normal on-sale ahead, one whose
  on-sale is to be announced, one with presales. Good: the right next time in the venue's time zone; no line for the unannounced one; no
  presale code anywhere.
- [ ] Turn reminders on when you want them (they are off until then), before submitting 1.3.0, whose store text mentions them:
  `aws ssm put-parameter --profile apps-admin --name /concertfinder/ON_SALE_REMINDER_HOURS --type String --value 24`, then redeploy. Good:
  the server's startup log says reminders are on, 24 hours ahead.
- [ ] Then save a show whose tickets go on sale tomorrow, with email alerts and push on. Good: one email and one push, about a day before.
