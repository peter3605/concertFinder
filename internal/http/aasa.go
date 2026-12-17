package http

import (
	"net/http"
)

// AASAHandler serves /.well-known/apple-app-site-association, the file iOS
// fetches to verify this domain's claim over its universal links.
//
// Served from Go rather than a Caddy handle block. The Caddyfile is already
// covered by ./scripts/check-deploy-config.sh, and putting the app identifier
// there would split the app's identity across two files that are validated by
// different tooling.
//
// Apple's requirements, all of which are silent failures if broken: served
// over valid TLS, no redirects, Content-Type application/json, and no query
// string. There is deliberately no .json extension on the path.
type AASAHandler struct {
	// AppID is "<TeamID>.<BundleID>".
	AppID string
}

func (h *AASAHandler) Get(w http.ResponseWriter, r *http.Request) {
	// An unconfigured deployment must 404 rather than serve an association
	// naming an empty app. iOS caches this file, and a bad one teaches the
	// device the domain does not belong to the app.
	if h.AppID == "" {
		http.NotFound(w, r)
		return
	}
	// Only the two auth return paths are claimed, the OAuth return and the
	// email sign-in link (CF-33), plus /login when it carries an invite.
	// Claiming "*" would route every link on the domain into the app,
	// including the privacy and terms pages that App Review opens in a
	// browser.
	//
	// /login is claimed only with an invite, which the app reads as "open
	// Create an account with this code filled in" (iOS InviteLink). Plain
	// /login stays in the browser: it is where a web sign-in starts, and
	// an app opening on it would take a person who chose the website away
	// from it. Before that claim, /login with an error is excluded. That is
	// loginRefusalURL, the web's refused-signup redirect, which carries the
	// invite back beside the error. It must land on the web page that shows
	// the reason, not in an app that ignores the link. Order matters: iOS
	// stops at the first component that matches.
	//
	// Both query patterns are "?*" (one or more characters), not "*". Apple
	// documents "*" as matching zero characters but not how a missing query
	// item is treated. "?*" cannot match an absent item either way, so an
	// absent error never triggers the exclusion and an absent invite never
	// claims plain /login. An empty error value (never sent) is not
	// excluded, and the app ignores any link with an error.
	//
	// The app must handle the link before this claim ships. An installed
	// build without InviteLink would open from it and drop the code, so
	// this waits until a build with it is live on the App Store.
	//
	// iOS caches this file, so the email path ships here ahead of any app
	// build that handles it. Until one does, an installed app that receives
	// the link has nothing to do with it; the web confirmation page is what
	// a browser gets.
	//
	// webcredentials is a separate service from applinks and is NOT optional
	// here: ASWebAuthenticationSession's https(host:path:) callback -- the only
	// way an https redirect can end the auth sheet, since a custom scheme would
	// mean abandoning the universal link -- validates the domain through
	// webcredentials, not applinks. Without it iOS refuses to start the session
	// at all. Both services must name the app, and the simulator does not
	// enforce this, so it only shows up on a device.
	writeJSON(w, map[string]any{
		"applinks": map[string]any{
			"details": []map[string]any{
				{
					"appIDs": []string{h.AppID},
					"components": []map[string]any{
						{"/": "/app/auth/callback", "comment": "OAuth return"},
						{"/": "/app/auth/email", "comment": "Email sign-in link"},
						{
							"/":       "/login",
							"?":       map[string]string{"error": "?*"},
							"exclude": true,
							"comment": "Refused web sign-up: stays in the browser",
						},
						{
							"/":       "/login",
							"?":       map[string]string{"invite": "?*"},
							"comment": "Invite link: opens Create an account with the code",
						},
					},
				},
			},
		},
		"webcredentials": map[string]any{
			"apps": []string{h.AppID},
		},
	})
}
