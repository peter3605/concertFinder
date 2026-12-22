# 0004: On-sale times and reminders

2026-12-21, CF-B44

**Question.** Where does the on-sale time live, who is reminded, and what does the setting do when nobody sets it?

**Choice.**
1. **On the shared show row**, beside status and under the same rules: newest answer wins, the fallback chain leaves it alone. It is a
   fact about the event, not about a person.
2. **The hourly sweep and the notice ledger from decision 0002**, kind `on_sale`, one row per show and channel for good. A reminder already sent
   is not sent again if the time then moves: one was asked for, and the card shows the new time.
3. **Recipients** are people who saved the show or have an alert for one of its artists, on the alert channels. No new opt-in.
4. **Unset means off.** `ON_SALE_REMINDER_HOURS` has no default lead time, because CFI-11 says a merge with nothing set behaves as before, and this
   one starts sending mail and push. Peter turns it on with one parameter (24 recommended: on-sales are usually at 10 in the morning, so the
   reminder comes the morning before). The on-sale line on cards does not depend on it.
5. **Presale codes are never read or shown**; presales are shown, never announced.

**Rejected.** Scheduling a job at the on-sale time: a moved time leaves a wrong job behind, and it cannot see who saved the show since.
