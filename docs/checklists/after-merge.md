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

## After deploy

## iOS 1.0.1

## iOS 1.1.0
