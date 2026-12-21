# CF-B39: Link the website to the App Store and stop describing it as Spotify-only

Story: https://www.notion.so/438074d920fe811198c0cefa1a3dfaae
Depends on: none
Checks: scripts/test.sh

## Goal
A visitor can get from the website to the iPhone app, and the site describes what everyone can use:
picking artists and genres. Today nothing links to the App Store, and the page metadata describes a
feed built from Spotify listening, which only five accounts can have.

## Context to read
- `CLAUDE.md`, "Spotify stays at five accounts" and "Display 'Powered by Spotify'".
- `web/index.html`, `web/public/site.webmanifest`, `web/src/pages/login.tsx`,
  `web/src/pages/app-callback.tsx`, `web/src/pages/discover.tsx`.
- `ios/project.yml`, `CF_APP_STORE_APP_ID`; `ios/ConcertFinder/App/RootView.swift`, `AppStoreLink`.
- `internal/http/discover_seed_radius_test.go`: a test that only relates two constants.

## What to build
- `web/src/lib/app-store.ts`: the app ID and the listing URL, `https://apps.apple.com/app/id<ID>`. The
  pages take it from here.
- A plain text link on the login page, below the card's tabs and visible on both: "Get the iPhone app".
  On the app-callback page, a list item for someone without the app: "If you don't have the app yet,
  get it from the App Store", linked. No badge artwork, no Apple logo.
- `<meta name="apple-itunes-app" content="app-id=6838972709">` in `index.html`. No `app-argument`.
- Copy. Description, `og:description` and `twitter:description`: "Pick the artists and genres you like
  and see their upcoming shows near you, in one feed." Manifest description: the same sentence.
  Discover section: "A sample of what's on sale, not picked for you. Create an account, pick artists and
  genres, and see shows in your own city."
- A Go test in `internal/http` that reads `web/index.html`, `web/src/lib/app-store.ts` and
  `ios/project.yml` and fails if any of the three IDs is missing or differs, and that the metadata in
  `index.html` and `site.webmanifest` does not mention Spotify or listening (leave
  `og:image:alt` out: it describes the picture).

## Out of scope
`og.png` and `og.svg`, and the alt text that describes them. Android. Changing any Spotify button,
attribution, or refusal message. Store copy. Mentioning Spotify as a partner anywhere.

## Done when
- [ ] The three IDs agree, by the new test, which also fails when one is missing.
- [ ] The metadata assertions above, by the same test file.
- [ ] Both pages link to the listing through `app-store.ts`, by reading; the site typechecks and builds.
- [ ] A full `scripts/test.sh` passes.

## After merge (Peter)
The banner in Safari on an iPhone. The orchestrator lists it.

## Tests this task may change or remove
none

## Invariants
- CFI-2: the attribution stays wherever Spotify-derived data is shown; none of that changes here.
