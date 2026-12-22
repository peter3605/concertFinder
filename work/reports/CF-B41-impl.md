# CF-B41 implementation report

Status: DONE
Summary: Version 1.2.0 (build 4 left alone), `whats_new` required and written, store text updated, the two
CF-B38b leftovers fixed, `songkick` label test added, and `scripts/ios-test.sh` now builds through
`xcodebuild_scrubbed` so it cannot write the shell's tokens into `ios/build`.

Files changed:
- ios/project.yml (changed): MARKETING_VERSION 1.2.0
- scripts/release/release.conf (changed): `whats_new` in STORE_COPY_FIELDS, comment updated
- docs/store-copy.md (changed): What's New, its intro, "Early access" paragraph, review-notes sentence
- ios/ConcertFinder/Features/Auth/LoginView.swift (changed): accessibility label on the invite email field
- ios/ConcertFinder/Features/Auth/InviteRequestModel.swift (changed): unreachable `case 429` removed, comment on `.throttled`
- ios/ConcertFinderTests/ModelDecodingTests.swift (changed): `songkick` case in `ticketLinkLabelsCoverRetiredSources`
- scripts/ios-test.sh (changed): sources `scripts/release/lib/build-env.sh`, calls `xcodebuild_scrubbed`, with a comment saying why

Done when:
- check-release-ready.sh passes with whats_new required: run after the full ios-test; last lines "== Every check that needs no signing passed."
- Version 1.2.0, build 4: script output "project.yml: version 1.2.0, build 4"
- Store text within limits, no REPLACE_ME: script output, whats_new 209 / 4000, all fields ok
- Stored `songkick` link shows "Songkick": extended `ticketLinkLabelsCoverRetiredSources` (part of the full run)
- A real 429 still shows its message: existing test, unchanged, in the full run (the `.throttled` branch handles it)
- Full ios-test passes, build-secrets step included: ios/build was absent beforehand (cold build); after the run the script's build-secrets steps reported "clean - no secret found in ios/build/"

Checks: scripts/test.sh: not needed (no Go, site or deploy-config change)
        scripts/ios-test.sh: 111 tests passed, last line "== ios checks passed"
        scripts/release/check-release-ready.sh: last line "The signed half is archive.sh, run by someone with the signing identity."
Migrations: none
Golden files regenerated: none
Tests changed or removed: ticketLinkLabelsCoverRetiredSources gained a songkick case (allowed by the brief); none removed; no test pinned 1.1.0
Deviations from the brief: none
Questions for the orchestrator: none
