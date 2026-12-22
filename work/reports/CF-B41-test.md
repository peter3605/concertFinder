# CF-B41 test report

Status: PASS
Checks: scripts/test.sh: not needed (the brief names only the iOS and release scripts)
        scripts/ios-test.sh: full run, 112 tests passed, last line "== ios checks passed"
        scripts/release/check-release-ready.sh, run after it: exit 0, last lines "==> Every check that needs no
        signing passed." / "The signed half is archive.sh, run by someone with the signing identity."

Done when:
- check-release-ready.sh passes with `whats_new` required: checked by that run ("whats_new 209 / 4000 ok")
- Version 1.2.0, build 4: checked by its output, "project.yml: version 1.2.0, build 4"
- Store text: checked by reading the diff of docs/store-copy.md against the brief (wording, placement, nothing
  else in the fields changed); every field within its limit; grep finds no REPLACE_ME
- Stored `songkick` link decodes and shows "Songkick": proven by `storedSongkickLinkStillDecodes` (added) and
  `ticketLinkLabelsCoverRetiredSources`. The latter alone never decoded anything
- A real 429 shows its message: proven by `aRefusalShowsTheSpecMessageAndKeepsTheAddress` (429 case, through
  the real APIClient)
- Full ios-test.sh passes: the run above
- Build-secrets step passes after a full ios-test.sh: "clean - no secret found". My shell held two exported
  token variables of 16+ characters, so its value scan had something to find; neither variable's name nor
  value is in ios/build. My run was incremental on the tree the implementer's run left (I did not delete it),
  and it updated Xcode's XCBuildData folder. The cold build is the implementer's claim, not mine
- `xcodebuild_scrubbed` under `set -euo pipefail`: checked with a stub xcodebuild in bash 3.2. The exit status
  comes through, `if !` sees the failure, secret names are gone, and an environment with no secrets works
- Accessibility label and removal of `case 429`: checked by reading the diff. No test covers the label

Tests added:
- ios/ConcertFinderTests/ModelDecodingTests.swift: `storedSongkickLinkStillDecodes`, a songkick link from JSON

Failures: none

Beyond the brief:
- Low: `BUILD_SECRET_NAME_PATTERN` matches names only, and `DATABASE_URL` is not among them. If a shell exported
  one with a password, it would reach the build tree and the value scan would not look for it. It was empty here.
- Low: `.github/workflows/ios.yml` still calls plain `xcodebuild`. I did not check what that job's environment holds.
Notes: The `songkick` label assertion cannot fail if its `case` is deleted, because the default capitalizes to
"Songkick" too; the user sees the same text either way. 7 of the 11 XCTest-run tests skipped themselves; I did
not look into why.
