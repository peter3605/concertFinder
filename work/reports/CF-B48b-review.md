# CF-B48b review report

Verdict: CHANGES
Summary: Text, cap and test fixes do what the brief asks, and the new alerts bullet matches the code. No invariant is broken. Four
small wording fixes are left: two make the site's privacy page fully true, one stops the app promising too much, one restores lost facts.
Read only: I ran no scripts. Test and release-check results are from the two reports; I counted the review notes myself (3994).

Findings:
- [Should fix] web/src/pages/privacy.tsx:76: "removing one deletes what we found for it" is no longer true, and the new alerts bullet
  contradicts it: `db.DeleteUserCity` deletes only the snapshot, while `user_alert_baselines` and `user_alert_known` rows stay (the
  tester's new test proves it). Fix: "removing one deletes the list of shows we found there; what your alerts have covered is kept as
  described below."
- [Should fix] web/src/pages/privacy.tsx:78: the page never says we keep which new shows we already emailed or pushed
  (`user_digest_sent`), while the app's changed "What we store" now does ("already alerted ... about"). The gap is older than this task,
  but site and app should agree. Fix: open the bullet with "A note of which new shows we have already emailed or notified you about, which
  canceled or postponed shows we have told you about, and which shows we have sent you an on-sale reminder for, so we tell you once." Then
  replace "It is removed when the show is": "Notes about new shows are kept for at least 180 days after we send them, and until the show is
  removed from our listings; the others go when the show does. Deleting your account removes them all." (`PruneOldDigestSent(180)`,
  `PruneShowNotices`, users cascade.)
- [Should fix] ios/ConcertFinder/Features/Feed/FeedView.swift:415: "We'll notify you ... before tickets go on sale" names no shows and
  promises it outright. Reminders cover only saved shows and artists with an alert, only the public sale, and only while the server's
  setting is on (unset is the default, CFI-11). Settings already says "can include". Fix, last sentence: "We'll notify you when an artist
  you get alerts for adds a show near you, or a show you saved is canceled or postponed. Alerts can include a reminder before those shows
  go on sale."
- [Should fix] docs/store-copy.md:150: the brief says shorten "without losing a fact" and that the line shows only for a *future* on-sale.
  Lost: the link opens in a browser; "future". Fix: "link that needs no sign-in" becomes "link that opens in a browser, no sign-in"; "labels
  on saved shows, and on-sale lines, show only if" becomes "labels and future on-sale times show only if" (labels are on feed cards too).
  I counted the result: 3998 of 4000.
- [Note] web/src/pages/privacy.tsx:193, for the tester's finding 1, which is already going back. Suggested: "Turn the weekly digest and
  alerts on or off in Settings, and push notifications in the iPhone app. The alerts and push switches also control notices about saved
  shows and on-sale reminders. The unsubscribe link in any email turns off all of these emails; messages you ask for, such as sign-in
  links, still arrive."
- [Note] ios/ConcertFinder/Features/Feed/FeedView.swift:453: the offer is a half-height sheet that does not scroll, and its text grew. At
  large text sizes it may clip. Not new, and nobody has looked; it belongs on the after-merge list.
- [Note] The sleep cap and test fixes are right; the added retention test runs the janitor in its own database. Both reported deviations are right.

Invariants checked: CFI-3, CFI-6, CFI-7 (words only, nothing new is sent), CFI-11, CFI-12 all hold.
For the orchestrator: `docs/checklists/after-merge.md`, in the CF-B47 section, says the app's privacy text is unchanged; "What we store" in
the app has now changed, so reword it and ask Peter to read that too. Add the offer sheet at large text sizes.

## Round 2

Verdict: PASS
Summary: All four "Should fix" findings are fixed as worded, and "Your choices" now matches the code. No new findings.
Read only: I ran no scripts; check results are from the tester's Round 2. I recounted every store field: review notes 3998/4000, rest as reported.

- Fixed, privacy.tsx places: matches `db.DeleteUserCity`, which removes the city and its snapshot only.
- Fixed, privacy.tsx notices: matches `PruneOldDigestSent(180)` (age and show gone, both) and `PruneShowNotices`. The app's "What we
  store" names the same record more briefly; the two agree.
- Fixed, privacy.tsx "Your choices": `ListOwedShowNotices` and `ListOwedOnSaleReminders` select on the alerts and push switches;
  `OptOutAllEmail` clears digest and alerts.
- Fixed, FeedView.swift offer: names whose shows, and "can include" stays true with reminders off.
- Fixed, store-copy.md review notes: "opens in a browser" and "future" are back.
- [Note] Offer sheet scrolling was rightly left out: the content has a Spacer, so it is not one line. It is on the after-merge list.
- [Note] The tester's second Go test pins the 180 days, the unsubscribe link and account deletion that the page now states.

Invariants checked: CFI-3, CFI-6, CFI-7, CFI-11, CFI-12 all hold.
For the orchestrator: none. Both after-merge edits asked for in round 1 are in.
