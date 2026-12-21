# After merge: what only Peter can check or do

The loop builds and tests everything it can locally. These are the steps that need production, a
real device, real email, the Apple or Spotify account, or an AWS change. The orchestrator adds to
this file as stories finish; work through it after each merge.

Format: `- [ ] CF-NN: what to do or check, and what "good" looks like`.

## Already waiting, whatever the loop does

- [ ] CF-06: rotate the Ticketmaster key (steps on the board). The Songkick half becomes "delete
  `/concertfinder/SONGKICK_API_KEY` from Parameter Store" once CF-B40 is deployed.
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

## iOS 1.2.0

- [ ] CF-B38: on a phone, Create an account, "No code? Ask for an invite". Good: "Request received".
  Approve it on `/admin`, open the link in the email on the phone: the app opens with the code filled in.

## iOS 1.3.0
