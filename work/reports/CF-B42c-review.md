# CF-B42c review report

Verdict: CHANGES
Summary: The right change and close to done: it matches the spec's copy and routes, asks iOS only on "Notifications", and gates its own
answers on sign-out. CHANGES because of the tester's reload bug, confirmed by reading, and two small fixes that belong in the same round.
I ran no script. Paths are under `ios/ConcertFinder/`. The tester's diagnosis and direction are right (keep any bell changed since that load was sent). The first
finding says how.

Findings:
- [Should fix] Features/Picks/PicksModel.swift:86 (`load`), 133 (`add`), 157 (`remove`): fix the same fault for artist adds and removes with it.
  It is older than this task but costs more now: an artist removed during a reload comes back with a live bell, and pressing it subscribes to
  an artist nobody searches for, the promise the spec's "Removing a pick turns its alert off" exists to prevent. One mechanism covers all three:
  - Keep `private var revision = 0` and `private var settled: [String: (revision: Int, pick: ArtistPick?)] = [:]`, by attraction ID.
  - When an add, remove or bell **succeeds** (after its generation check, before its first further await), raise `revision` and store the
    artist's copy as it now is, `alerts` included; nil for a removal.
  - `load()` notes `revision` before sending. After replacing `artists`, apply each `settled` entry with a higher revision (nil removes it;
    otherwise replace in place, or append), then `pendingAlerts` as today.
  - A failed change records nothing and leaves any earlier entry: on-succeeded then off-failed, during one reload, must still end on.
  - `reset()` clears it. Do not merely keep `pendingAlerts` longer, or drop the reload's answer.
  - Tests beside the tester's: a bell turned off, an add and a remove, each finishing during a slow reload; on-succeeded then off-failed; and
    a load sent after a change takes the server's answer (a feed bell must still show). Leave genre chips.
- [Should fix] Features/Picks/PicksModel.swift:138, 161, 192 (the `defer` blocks): they run ungated after sign-out. If the next account has a
  request out for the same artist, the old one clears its busy mark and `pendingAlerts` entry, so a second tap goes through. The brief says a late
  answer changes nothing. Fix: in each `defer`, clear only when `sent == generation` (`reset()` has already emptied both). Test: extend
  `aLateSuccessAfterSignOutLeavesTheNextAccountsPickAlone` with a slower bell for the next account and check `busyArtistIDs` still holds it.
- [Note] Features/Onboarding/OnboardingModel.swift:168: after `setPickAlerts` succeeds the held picks still say `alerts: false`, so Settings
  shows every bell off until its reload answers, and for good if that fails. Cheap to include: set every held pick's `alerts` to true there.
- [Note] Features/Settings/SettingsView.swift:48: the flicker the tester saw sends nothing wrong; one `.onChange` per field would remove it.
- [Note] Features/Picks/AlertPrompt.swift (`AlertPromptSections`): with no address, an address field appears with no reason given. The site
  says "There's no email address on your account." The same line above the field would match it.
- [Note] Features/Picks/PicksEditor.swift:72: small target beside Remove; VoiceOver isn't told the prompt appeared. Check on a device.
- [Note] App/ConcertFinderApp.swift:108: "the other direction needs nothing" is not quite true: opening the picks page while a feed bell's
  request is still out can read the old state. It lasts until the next load, and a tap only repeats the subscribe.
- [Note] Core/Auth/AuthController.swift:382: older: the emailed link can write the profile back after sign-out, as `EmailAddressSections` did.

Tests: they would fail if the model were wrong; none was changed beyond the stub's field. The two reported deviations are reasonable.
Invariants checked: CFI-2 (no Spotify call or wording), CFI-3 (`alerts` optional; an older server ignores `?alerts=off`), CFI-5 (holds on
screen; the `defer` finding is about controls, not data), CFI-6, CFI-7 (switch off by default; only a press opts in), CFI-11: all hold.
For the orchestrator: `docs/checklists/after-merge.md` covers CF-B42 on the site only. Add the app: bells and prompt on a device, permission
allowed and refused, the emailed link while the prompt waits, large text, VoiceOver. The older feed primer can still ask about push after "Not now".

## Round 2

Verdict: PASS
Summary: Both should-fix findings and the three cheap notes are done, as small as asked. I read PicksModel, AlertPrompt and PickAlertTests in full, the other files as diffs; I ran no
script (the tester's final full run ends "== ios checks passed").

Round 1 findings:
- Fixed: the reload bug. `settle` runs after the generation check and before any await in `add`, `remove` and `toggleAlert`; `load()` applies
  only changes newer than its own start, in order, then the bells in flight. A failed change records nothing, `reset()` clears the records, and
  a load sent after a change takes the server's answer. Each case has a test that would fail without it.
- Fixed: the `defer` blocks of `add`, `remove` and `toggleAlert` check `sent == generation`; proven for bell and remove, `add` is the same line.
- Fixed: held picks show alerts on after onboarding's switch (recorded as a change too); the "no email address" line; one `.onChange` per
  Settings field, which follows the profile without sending anything.
- Unchanged, still notes: the small bell target and VoiceOver, the feed-bell comment in ConcertFinderApp.swift, the emailed link after sign-out.

Findings:
- [Note] Features/Picks/PicksModel.swift:281 (`toggle(_ genre:)`): its `defer` still clears its mark across a sign-out. Older, and the
  brief says genres stay as they are.

Invariants checked: CFI-2, CFI-3, CFI-5, CFI-6, CFI-7, CFI-11: all hold
For the orchestrator: as in round 1, `docs/checklists/after-merge.md` needs the app's device checks for CF-B42 (bells and prompt, permission
allowed and refused, the emailed link while the prompt waits, large text, VoiceOver).
