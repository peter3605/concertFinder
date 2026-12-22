// The App Store listing, in one place so no page spells it out. The ID is the
// same one as CF_APP_STORE_APP_ID in ios/project.yml and the apple-itunes-app
// tag in index.html; internal/http/app_store_link_test.go fails if they differ.
export const APP_STORE_APP_ID = '6838972709';
export const APP_STORE_URL = `https://apps.apple.com/app/id${APP_STORE_APP_ID}`;
