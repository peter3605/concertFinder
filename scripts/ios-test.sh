#!/usr/bin/env bash
# Builds the iOS app and runs its unit and UI tests on the first available iPhone simulator, the
# way ios.yml does. Separate from scripts/test.sh because it needs Xcode and takes minutes.
#
#   scripts/ios-test.sh                                                everything
#   scripts/ios-test.sh -only-testing:ConcertFinderTests/FiltersTests  narrowed (extra xcodebuild args)
#
# The Xcode project is generated from ios/project.yml and git-ignored. No signing is needed. Full
# output goes to .loop/ios-test.log; only failures are shown.
set -euo pipefail
cd "$(dirname "$0")/.."

step="start"
verdict_on_failure() {
  local rc=$?
  [ "$rc" -eq 0 ] || echo "== ios checks failed at: ${step}"
  exit "$rc"
}
trap verdict_on_failure EXIT
mkdir -p .loop
# xcodebuild serialises its whole environment into the build tree, so a token exported in the
# calling shell would be written to ios/build. xcodebuild_scrubbed removes secret-named variables first.
source scripts/release/lib/build-env.sh
log="$PWD/.loop/ios-test.log"

step="required tools"
for tool in xcodegen xcodebuild xcrun python3; do
  command -v "$tool" >/dev/null || { echo "scripts/ios-test.sh: $tool is not installed" >&2; false; }
done

# App Store processing parses these strictly and every Apple tool here does not (CF-43).
step="strict plist XML"; echo "== strict plist XML"
find ios -type d \( -name build -o -name DerivedData -o -name '*.xcodeproj' \) -prune -o \
  -type f \( -name '*.plist' -o -name '*.xcprivacy' -o -name '*.entitlements' \) -print0 \
  | xargs -0 python3 -B scripts/release/lib/release_kit.py strict-xml

cd ios
step="xcodegen generate"; echo "== xcodegen"
xcodegen generate --quiet

step="pick a simulator"
udid="$(xcrun simctl list devices available | awk -F'[()]' '/^ +iPhone/ {print $2; exit}')"
if ! [[ "$udid" =~ ^[0-9A-Fa-f-]{36}$ ]]; then
  echo "scripts/ios-test.sh: no available iPhone simulator" >&2
  false
fi

step="xcodebuild test"; echo "== xcodebuild test"
if ! xcodebuild_scrubbed test -project ConcertFinder.xcodeproj -scheme ConcertFinder \
  -destination "id=${udid}" -derivedDataPath build/DerivedData CODE_SIGNING_ALLOWED=NO "$@" \
  >"$log" 2>&1; then
  echo "-- failures (full output: .loop/ios-test.log)"
  grep -nE 'error:|failed|Testing failed|\*\* TEST FAILED' "$log" | head -60 || true
  false
fi
echo "   $(grep -cE "^Test [Cc]ase .* passed|^✔ Test .* passed" "$log" || true) tests passed"

if [ "$#" -eq 0 ]; then
  echo "== ios checks passed"
else
  echo "== ios partial run passed (not a full pass)"
fi
