package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const APIBase = "https://api.spotify.com/v1"

// SearchArtistResult is the minimal artist shape the /subscribe page needs.
// One image URL (medium size) if any; genres in the order Spotify returns.
type SearchArtistResult struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Genres   []string `json:"genres,omitempty"`
	ImageURL string   `json:"image_url,omitempty"`
}

// Client is a thin authenticated Spotify Web API client. Phase 1 exposes only
// what auth needs (GetMe). Affinity-source endpoints land in later files.
//
// One Client is shared by the whole process (main.go builds one and hands it
// to auth, the affinity service and the search handler), and that is what
// lets it carry the two limits below. Both are properties of the Spotify app,
// not of any one caller, so they have to live where every request passes.
type Client struct {
	HTTP *http.Client

	// sem bounds in-flight requests across the whole process. It lives here
	// rather than in the callers because no caller can see the others: one
	// HydrateSources has about 13 requests in flight (six sources, three top-
	// artist ranges, five concurrent playlists), river runs five jobs at
	// once, and the nightly affinity fanout lands them together — about 60
	// simultaneous requests against an app whose Personal-tier limits are
	// account-level and include short-burst rate limits. A bound in
	// HydrateSources would still multiply by the job count, and a bound on
	// the job count would not cover search or sign-in. Nil means unbounded
	// (a zero Client, as tests build); NewClient always sets it.
	sem chan struct{}

	// quota remembers a QUOTA_EXCEEDED so later calls fail without sending.
	quota quotaGate
}

// NewClient panics if httpClient is nil — the default http.Client has no
// timeout and would let a hung Spotify response wedge the affinity path.
// Callers must construct one with an explicit timeout. Concurrency is bounded
// at DefaultMaxConcurrency; use NewClientWithConcurrency to choose.
func NewClient(httpClient *http.Client) *Client {
	return NewClientWithConcurrency(httpClient, DefaultMaxConcurrency)
}

// NewClientWithConcurrency is NewClient with an explicit bound on in-flight
// requests (SPOTIFY_MAX_CONCURRENCY). A value below 1 means the default:
// zero slots would deadlock every call, and "unlimited" is the burst this
// exists to prevent.
func NewClientWithConcurrency(httpClient *http.Client, maxConcurrent int) *Client {
	if httpClient == nil {
		panic("spotify.NewClient: httpClient must be non-nil (set an explicit timeout)")
	}
	if maxConcurrent < 1 {
		maxConcurrent = DefaultMaxConcurrency
	}
	return &Client{HTTP: httpClient, sem: make(chan struct{}, maxConcurrent)}
}

type Me struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	// Email is only populated when the token includes the user-read-email
	// scope. Empty for legacy tokens issued before that scope was added.
	Email string `json:"email"`
}

// SearchArtists calls /v1/search?type=artist. Returns up to `limit` matches
// (max 20 — Spotify caps at 50 but 20 is plenty for a picker UI). Any HTTP
// error is returned verbatim so the handler can decide status codes.
func (c *Client) SearchArtists(ctx context.Context, accessToken, query string, limit int) ([]SearchArtistResult, error) {
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	q := "?type=artist&limit=" + fmt.Sprintf("%d", limit) + "&q=" + urlEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, APIBase+"/search"+q, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	// Search sends its own request rather than going through doGETRetry (a
	// picker should fail fast, not sit through retries), so it takes the same
	// gate by hand: a slot in the process-wide semaphore, and no request at
	// all while the quota is known to be used up.
	body, resp, err := c.send(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("spotify /search: %w", err)
	}
	if err := c.checkQuota429(resp, body); err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("spotify /search: %s: %s", resp.Status, string(body))
	}
	var out struct {
		Artists struct {
			Items []struct {
				ID     string   `json:"id"`
				Name   string   `json:"name"`
				Genres []string `json:"genres"`
				Images []struct {
					URL    string `json:"url"`
					Height int    `json:"height"`
				} `json:"images"`
			} `json:"items"`
		} `json:"artists"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode /search: %w", err)
	}
	results := make([]SearchArtistResult, 0, len(out.Artists.Items))
	for _, it := range out.Artists.Items {
		r := SearchArtistResult{ID: it.ID, Name: it.Name, Genres: it.Genres}
		// Pick a middle-sized image (~300px) if any; falls back to whatever
		// Spotify returned.
		if len(it.Images) > 0 {
			best := it.Images[0]
			for _, im := range it.Images {
				if im.Height > 0 && im.Height <= 320 && im.Height > best.Height {
					best = im
				}
			}
			r.ImageURL = best.URL
		}
		results = append(results, r)
	}
	return results, nil
}

// urlEscape avoids pulling url.QueryEscape's replacement of spaces with '+'
// — Spotify's search happily handles %20 too, but keep the escaping simple.
func urlEscape(s string) string {
	var b []byte
	for _, r := range s {
		switch {
		case r == ' ':
			b = append(b, '%', '2', '0')
		case r < 128 && (r == '-' || r == '_' || r == '.' || r == '~' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')):
			b = append(b, byte(r))
		default:
			for _, u := range []byte(string(r)) {
				b = append(b, '%')
				b = append(b, hexDigit(u>>4), hexDigit(u&0xF))
			}
		}
	}
	return string(b)
}

// send performs one request through the Client's gate (begin) and reads the
// body, holding the semaphore slot only until the body is read. It is the
// single-shot counterpart of doGETRetry, for the calls that do not retry.
func (c *Client) send(ctx context.Context, req *http.Request) ([]byte, *http.Response, error) {
	release, err := c.begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, nil, err
	}
	return body, resp, nil
}

func hexDigit(n byte) byte {
	if n < 10 {
		return '0' + n
	}
	return 'A' + n - 10
}

// ErrUserNotRegistered means Spotify accepted the login but refused the API
// call because the account is not on this app's User Management list, which
// on the Personal tier holds the owner plus at most five others. It is a deployment/configuration state, not a user
// error and not a transient failure, so retrying can never clear it — someone
// has to add the account in the Spotify developer dashboard.
var ErrUserNotRegistered = errors.New("spotify: user is not registered for this application")

// GetMe returns the current user's Spotify ID and display name.
func (c *Client) GetMe(ctx context.Context, accessToken string) (*Me, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, APIBase+"/me", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	body, resp, err := c.send(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("spotify /me: %w", err)
	}
	if err := c.checkQuota429(resp, body); err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusForbidden {
		// An app on Spotify's Personal tier only admits its owner and up to
		// five other accounts, each listed under User Management in the
		// developer dashboard. Everyone else authorizes successfully — Spotify
		// shows them the normal consent screen and hands back a valid token —
		// and is then refused on the very first API call with it.
		//
		// Distinguished here because it is not a fault the user can act on and
		// not a bug the operator can find in a log: the whole fix is adding
		// their Spotify account email to a dashboard list. Left as a generic
		// non-2xx it reached the browser as a bare 502.
		return nil, fmt.Errorf("%w: %s", ErrUserNotRegistered, string(body))
	}
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("spotify /me: %s: %s", resp.Status, string(body))
	}
	var m Me
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("decode /me: %w", err)
	}
	return &m, nil
}
