package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"
)

// ErrQuotaExceeded means Spotify refused a call because the app's quota is
// used up: a 429 whose body carries "reason": "QUOTA_EXCEEDED".
//
// Since the platform change of 2026-12-08 (in force for existing apps from
// 2027-01-07) this app sits on the Personal tier, whose quota is
// account-level: it is shared by every Personal app the owner holds, it is
// grouped into buckets of endpoints that share a limit, and the numbers are
// unpublished. That makes it a different thing from an ordinary 429, which is
// a short-burst rate limit that a Retry-After sleep clears. A used-up quota is
// not cleared by waiting thirty seconds and asking again, and every retry
// spends against the same exhausted allowance as the call it repeats — so
// this is returned at once, with no retry and no sleep, and the Client stops
// sending anything until quotaExhaustedUntil passes (see noteQuotaExceeded).
var ErrQuotaExceeded = errors.New("spotify: app quota exceeded")

// DefaultQuotaBackoff is how long the Client stays silent after a
// QUOTA_EXCEEDED that came without a usable Retry-After.
//
// Conservative on purpose. Spotify does not publish the quota window, so
// there is nothing to compute this from, and the two ways of being wrong are
// not symmetric: too short and the next caller spends a request learning what
// we already knew, against an allowance shared with the owner's other apps;
// too long and an affinity refresh is snoozed for an hour and a search says
// "try again later". The profile it would have refreshed stays in place, so
// the second is the mild one.
const DefaultQuotaBackoff = time.Hour

// DefaultMaxConcurrency bounds in-flight Spotify requests across the whole
// process (SPOTIFY_MAX_CONCURRENCY). See Client.sem.
const DefaultMaxConcurrency = 4

// quotaGate is the Client's memory of a used-up quota. A mutex rather than an
// atomic because the update is a compare-and-extend: two calls refused at
// nearly the same moment must leave the later deadline, never the earlier.
type quotaGate struct {
	mu    sync.Mutex
	until time.Time
}

// QuotaExhaustedUntil reports when the Client will next send a request after
// a QUOTA_EXCEEDED, or the zero time when it is not holding off. Callers use
// it for Retry-After headers and for snoozing jobs, so they wait exactly as
// long as the Client will.
func (c *Client) QuotaExhaustedUntil() time.Time {
	c.quota.mu.Lock()
	defer c.quota.mu.Unlock()
	if time.Now().Before(c.quota.until) {
		return c.quota.until
	}
	return time.Time{}
}

// noteQuotaExceeded starts (or extends) the silence after a QUOTA_EXCEEDED.
// The Retry-After is honoured as given, not clamped to maxRetryAfter: that
// clamp bounds how long a goroutine sleeps, and nothing sleeps here — this
// only decides when the next request may be sent.
func (c *Client) noteQuotaExceeded(retryAfterHeader string, now time.Time) {
	d := retryAfter(retryAfterHeader, now)
	if d <= 0 {
		d = DefaultQuotaBackoff
	}
	until := now.Add(d)
	c.quota.mu.Lock()
	defer c.quota.mu.Unlock()
	if until.After(c.quota.until) {
		c.quota.until = until
	}
}

func (c *Client) quotaExhausted(now time.Time) bool {
	c.quota.mu.Lock()
	defer c.quota.mu.Unlock()
	return now.Before(c.quota.until)
}

// begin is the gate every Spotify request passes through, immediately before
// it is sent: take a slot in the process-wide semaphore, then confirm the
// quota is not known to be used up. The returned release must be called once
// the response body has been read.
//
// The quota check comes after the slot on purpose. A caller can wait here
// behind others, and one of them may be the request that discovers the quota
// is gone; checking first would let every waiter send a request that is
// already known to fail.
//
// Acquiring respects ctx, so a scan or job deadline releases a caller that is
// queued behind a slow upstream rather than leaving it parked.
func (c *Client) begin(ctx context.Context) (release func(), err error) {
	release = func() {}
	if c.sem != nil {
		select {
		case c.sem <- struct{}{}:
			release = func() { <-c.sem }
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if c.quotaExhausted(time.Now()) {
		release()
		return nil, ErrQuotaExceeded
	}
	return release, nil
}

// isQuotaExceeded reports whether a 429 body says the quota is used up. Only
// "reason" distinguishes the two kinds of 429, and Spotify's error object
// nests its fields under "error", so both placements are read; a body that
// is not JSON, or has no reason, is an ordinary rate limit.
func isQuotaExceeded(body []byte) bool {
	if !bytes.Contains(body, []byte("QUOTA_EXCEEDED")) {
		return false
	}
	// "error" is decoded separately because its type varies: an object on
	// Web API errors, a bare string on OAuth ones. Decoding it as an object
	// in one pass would fail the whole body on a string and lose a top-level
	// reason with it.
	var v struct {
		Reason string          `json:"reason"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return false
	}
	if v.Reason == "QUOTA_EXCEEDED" {
		return true
	}
	var inner struct {
		Reason string `json:"reason"`
	}
	return json.Unmarshal(v.Error, &inner) == nil && inner.Reason == "QUOTA_EXCEEDED"
}

// checkQuota429 is the shared handling of a 429 for the request paths that do
// not go through doGETRetry (SearchArtists, GetMe). It returns
// ErrQuotaExceeded, having started the silence, when the 429 is a quota
// refusal, and nil when it is an ordinary rate limit for the caller to handle
// as before.
func (c *Client) checkQuota429(resp *http.Response, body []byte) error {
	if resp.StatusCode != http.StatusTooManyRequests || !isQuotaExceeded(body) {
		return nil
	}
	c.noteQuotaExceeded(resp.Header.Get("Retry-After"), time.Now())
	return ErrQuotaExceeded
}
