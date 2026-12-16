package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/peterho/concertfinder/internal/auth"
)

const testAppID = "L3MY7DN27B.com.concertfinder.ph"

func serveAASA(t *testing.T, appID string) *httptest.ResponseRecorder {
	t.Helper()
	h := &AASAHandler{AppID: appID}
	rec := httptest.NewRecorder()
	h.Get(rec, httptest.NewRequest(http.MethodGet, "/.well-known/apple-app-site-association", nil))
	return rec
}

// An unconfigured deployment must 404. Serving an association that names an
// empty app is worse than serving nothing, because iOS caches the file and
// learns that the domain does not belong to the app.
func TestAASAUnconfiguredIs404(t *testing.T) {
	if got := serveAASA(t, "").Code; got != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", got)
	}
}

// Two services, not one. applinks is what routes the callback link into the
// app; webcredentials is what lets ASWebAuthenticationSession's
// https(host:path:) callback end the auth sheet. Dropping webcredentials makes
// iOS refuse to start the session, and the app hangs on the Spotify page with
// no error -- which is exactly how it shipped the first time.
func TestAASANamesAppInBothServices(t *testing.T) {
	rec := serveAASA(t, testAppID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}

	var body struct {
		Applinks struct {
			Details []struct {
				AppIDs     []string         `json:"appIDs"`
				Components []map[string]any `json:"components"`
			} `json:"details"`
		} `json:"applinks"`
		WebCredentials struct {
			Apps []string `json:"apps"`
		} `json:"webcredentials"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(body.Applinks.Details) != 1 || len(body.Applinks.Details[0].AppIDs) != 1 ||
		body.Applinks.Details[0].AppIDs[0] != testAppID {
		t.Errorf("applinks appIDs = %v, want [%s]", body.Applinks.Details, testAppID)
	}
	if len(body.WebCredentials.Apps) != 1 || body.WebCredentials.Apps[0] != testAppID {
		t.Errorf("webcredentials apps = %v, want [%s]", body.WebCredentials.Apps, testAppID)
	}

	// The claim stays scoped to the two auth return paths, OAuth and the
	// email sign-in link (CF-33), and to /login with an invite, behind an
	// exclusion for /login with an error. "*" would pull the privacy and
	// terms pages, which App Review opens in a browser, into the app. The
	// email path must match auth.EmailLinkPath, or the link the mail carries
	// is not the one iOS hands to the app. Pinned exactly, order included,
	// because iOS stops at the first match.
	comps := body.Applinks.Details[0].Components
	want := []map[string]any{
		{"/": "/app/auth/callback", "comment": "OAuth return"},
		{"/": auth.EmailLinkPath, "comment": "Email sign-in link"},
		{
			"/": "/login", "?": map[string]any{"error": "?*"}, "exclude": true,
			"comment": "Refused web sign-up: stays in the browser",
		},
		{
			"/": "/login", "?": map[string]any{"invite": "?*"},
			"comment": "Invite link: opens Create an account with the code",
		},
	}
	if !reflect.DeepEqual(comps, want) {
		t.Errorf("components =\n%v\nwant\n%v", comps, want)
	}
}

// Which links open the app, evaluated the way iOS evaluates the file: in
// order, first match wins, an excluding match keeps the link in the browser.
// The matcher covers only what this file uses (literal paths and "?*" query
// patterns), and treats a missing query item as empty, which "?*" fails
// either way.
func TestAASAClaimsOnlyInviteLinks(t *testing.T) {
	rec := serveAASA(t, testAppID)
	var body struct {
		Applinks struct {
			Details []struct {
				Components []map[string]any `json:"components"`
			} `json:"details"`
		} `json:"applinks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	comps := body.Applinks.Details[0].Components

	opensApp := func(raw string) bool {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		for _, c := range comps {
			if c["/"] != u.Path {
				continue
			}
			match := true
			if query, ok := c["?"].(map[string]any); ok {
				for key, pattern := range query {
					if pattern != "?*" {
						t.Fatalf("matcher does not understand query pattern %v", pattern)
					}
					if q.Get(key) == "" {
						match = false
					}
				}
			}
			if !match {
				continue
			}
			return c["exclude"] != true
		}
		return false
	}

	for raw, want := range map[string]bool{
		"https://concertfinder.app/app/auth/callback?code=x":                       true,
		"https://concertfinder.app/app/auth/email?token=x":                         true,
		"https://concertfinder.app/login?invite=ABCD2345":                          true,
		"https://concertfinder.app/login":                                          false,
		"https://concertfinder.app/login?invite=":                                  false,
		"https://concertfinder.app/login?error=invite_invalid&invite=ABCD2345":     false,
		"https://concertfinder.app/login?invite=ABCD2345&error=invite_not_spotify": false,
		"https://concertfinder.app/login?error=spotify_full":                       false,
		"https://concertfinder.app/privacy":                                        false,
		"https://concertfinder.app/terms":                                          false,
		"https://concertfinder.app/":                                               false,
	} {
		if got := opensApp(raw); got != want {
			t.Errorf("%s opens the app = %v, want %v", strings.TrimPrefix(raw, "https://concertfinder.app"), got, want)
		}
	}
}
