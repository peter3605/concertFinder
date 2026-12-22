package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/spotify"
)

// SubscribedArtistsHandler serves the CRUD endpoints for the per-artist
// subscription list plus the Spotify search proxy that powers the picker UI.
type SubscribedArtistsHandler struct {
	Pool    *pgxpool.Pool
	Spotify *spotify.Client
	Tokens  *auth.TokenService
}

type subscribeRequest struct {
	// DisplayName is optional but strongly encouraged so the "manage
	// subscriptions" list can render names without a batch call back to
	// Spotify. Callers that already know the name (subscribe from a concert
	// row, subscribe from the search results) should always send it.
	DisplayName string `json:"display_name,omitempty"`
}

// artistIDParam is the {artistID} segment, decoded exactly once (CF-B42d).
// chi routes on URL.RawPath when net/http kept one, so the parameter is then
// still escaped: the site's encodeURIComponent("tm:X") arrives as "tm%3AX",
// which was stored as it came and matched no act. Without a RawPath the
// router saw the already-decoded path, and decoding that again would turn a
// literal percent sign into something else.
func artistIDParam(r *http.Request) (string, error) {
	id := chi.URLParam(r, "artistID")
	if r.URL.RawPath != "" {
		decoded, err := url.PathUnescape(id)
		if err != nil {
			return "", err
		}
		id = decoded
	}
	return strings.TrimSpace(id), nil
}

func (h *SubscribedArtistsHandler) Post(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	artistID, err := artistIDParam(r)
	if err != nil {
		http.Error(w, "artist_id is not a valid escape", http.StatusBadRequest)
		return
	}
	if artistID == "" {
		http.Error(w, "artist_id required", http.StatusBadRequest)
		return
	}
	// Both of these land in a primary key and a stored column, and neither is
	// anything but caller-supplied: a Spotify artist ID is 22 base62
	// characters and the display name is whatever the client says it is.
	if len(artistID) > maxArtistIDLen {
		http.Error(w, "artist_id is too long", http.StatusBadRequest)
		return
	}
	var req subscribeRequest
	// Body is optional — if the caller omits it, decode fails silently.
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req)
	displayName := strings.TrimSpace(req.DisplayName)
	if len(displayName) > maxDisplayNameLen {
		http.Error(w, "display_name is too long", http.StatusBadRequest)
		return
	}
	subscribed, err := db.SubscribeArtist(r.Context(), h.Pool, u.ID, artistID, displayName, maxSubscribedArtists)
	if err != nil {
		slog.Error("subscribe artist failed", "err", err, "user", u.ID)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !subscribed {
		// 409, not 429: nothing about waiting helps. Unsubscribing from
		// something does.
		http.Error(w, "you have reached the maximum number of artist subscriptions; remove one to add another", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *SubscribedArtistsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	artistID, err := artistIDParam(r)
	if err != nil {
		http.Error(w, "artist_id is not a valid escape", http.StatusBadRequest)
		return
	}
	if artistID == "" {
		http.Error(w, "artist_id required", http.StatusBadRequest)
		return
	}
	if len(artistID) > maxArtistIDLen {
		http.Error(w, "artist_id is too long", http.StatusBadRequest)
		return
	}
	if err := db.UnsubscribeArtist(r.Context(), h.Pool, u.ID, artistID); err != nil {
		slog.Error("unsubscribe artist failed", "err", err, "user", u.ID)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// List returns the user's full subscribed list. Ordered by name.
func (h *SubscribedArtistsHandler) List(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	rows, err := db.ListSubscribedArtists(r.Context(), h.Pool, u.ID)
	if err != nil {
		slog.Error("list subscribed failed", "err", err, "user", u.ID)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// Reshape to a public JSON shape without leaking DB struct tags.
	out := make([]map[string]string, 0, len(rows))
	for _, a := range rows {
		out = append(out, map[string]string{"id": a.SpotifyArtistID, "name": a.DisplayName})
	}
	writeJSON(w, map[string]any{"artists": out})
}

// SearchArtists proxies to Spotify's /v1/search?type=artist using the
// caller's own access token (refreshed on demand). Frontend debounces the
// input so this doesn't fire on every keystroke.
func (h *SubscribedArtistsHandler) SearchArtists(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// Spotify search is for people with a Spotify connection, and nobody
	// else (docs/public-path.md §7): a picks-only or disconnected account
	// gets a 403 before any token is asked for, let alone a search sent.
	// Picks use the Ticketmaster picker for everyone. Checked ahead of the
	// empty-query shortcut so the answer does not depend on what was typed.
	// The full user is what RequireUser already loaded; without it only the
	// identity half can be checked, and AccessTokenFor below catches the rest.
	full, hasFull := auth.FullUserFromContext(r.Context())
	if u.SpotifyUserID == "" || (hasFull && !full.HasSpotifyCredential()) {
		http.Error(w, "artist search needs a Spotify sign-in", http.StatusForbidden)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSON(w, map[string]any{"artists": []any{}})
		return
	}
	// This endpoint forwards to Spotify's /v1/search under the app's client
	// ID, so the size of what we forward is our problem and not the caller's.
	// The per-user token bucket in front of the route bounds how often; this
	// bounds how much.
	if len(query) > maxSearchQueryLen {
		http.Error(w, "q is too long", http.StatusBadRequest)
		return
	}
	token, err := h.Tokens.AccessTokenFor(r.Context(), u.ID)
	if errors.Is(err, auth.ErrSpotifyDisconnected) {
		// A Spotify account that disconnected (DELETE /me/spotify-connection)
		// is in the same position as one that never connected. Not a 502:
		// nothing upstream failed, and retrying will not help.
		http.Error(w, "artist search needs a Spotify sign-in", http.StatusForbidden)
		return
	}
	if err != nil {
		slog.Error("search artists: token failed", "err", err, "user", u.ID)
		http.Error(w, "spotify token error", http.StatusBadGateway)
		return
	}
	results, err := h.Spotify.SearchArtists(r.Context(), token, query, 10)
	if errors.Is(err, spotify.ErrQuotaExceeded) {
		// The app's Spotify quota is used up, and it is shared across the
		// owner's Personal-tier apps, so nothing about this request or this
		// user caused it and a retry in a second cannot clear it. Not a 502:
		// nothing is broken, it is busy. 503 with Retry-After says when the
		// client will actually send requests again, so a caller that honours
		// it does not spend its retry on a refusal we already know about.
		writeQuotaRetryAfter(w, h.Spotify.QuotaExhaustedUntil(), time.Now())
		http.Error(w, "Spotify search is busy right now, try again later", http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		slog.Warn("search artists: spotify error", "err", err, "user", u.ID)
		http.Error(w, "spotify search failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{"artists": results})
}

// writeQuotaRetryAfter sets Retry-After to the whole seconds until the Spotify
// client next sends a request. Rounded up, and at least one second: a zero
// or truncated value would invite a retry a moment before the client is
// willing to send, which is a guaranteed second refusal. A zero until (the
// window lapsed between the refusal and here) still sends one second rather
// than omitting the header.
func writeQuotaRetryAfter(w http.ResponseWriter, until, now time.Time) {
	secs := int64(math.Ceil(until.Sub(now).Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.FormatInt(secs, 10))
}
