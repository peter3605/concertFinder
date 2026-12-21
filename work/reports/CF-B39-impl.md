# CF-B39 implementation report

Status: DONE
Summary: Added web/src/lib/app-store.ts, linked the App Store from the login and app-callback pages, added the apple-itunes-app tag, replaced the Spotify-only copy in metadata, manifest and Discover, and added a Go test relating the three IDs and checking metadata.

Files changed:
- web/src/lib/app-store.ts (new): app ID and listing URL
- web/src/pages/login.tsx (changed): "Get the iPhone app" link below the tabs, visible on both
- web/src/pages/app-callback.tsx (changed): list item linking to the App Store
- web/src/pages/discover.tsx (changed): new section copy
- web/index.html (changed): apple-itunes-app meta, description/og/twitter copy
- web/public/site.webmanifest (changed): description
- internal/http/app_store_link_test.go (new): ID agreement, missing/different cases, metadata has no Spotify/listening

Done when:
- Three IDs agree, test fails when missing: TestAppStoreIDsAgree, TestAppStoreIDCheckFailsOnMissingOrDifferent
- Metadata assertions: TestSiteMetadataDoesNotMentionSpotify (og:image:alt line excluded)
- Both pages link via app-store.ts: by reading; the full run builds the site
- Full run: scripts/test.sh

Checks: scripts/test.sh: last line "== all checks passed"
        scripts/ios-test.sh: not needed
Migrations: none
Golden files regenerated: none
Tests changed or removed: none
Deviations from the brief: none
Questions for the orchestrator: none
