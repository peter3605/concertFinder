package spotify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// scripted answers every request with the same status, header and body, and
// counts what was sent. It is a RoundTripper rather than an httptest server
// so SearchArtists and GetMe, which build their URLs from APIBase, can be
// driven through it too.
type scripted struct {
	status     int
	retryAfter string
	body       string
	calls      atomic.Int32
}

func (s *scripted) RoundTrip(r *http.Request) (*http.Response, error) {
	s.calls.Add(1)
	h := http.Header{"Content-Type": []string{"application/json"}}
	if s.retryAfter != "" {
		h.Set("Retry-After", s.retryAfter)
	}
	return &http.Response{
		StatusCode: s.status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(s.body)),
		Request:    r,
	}, nil
}

const quotaBody = `{"error":{"status":429,"message":"Quota exceeded","reason":"QUOTA_EXCEEDED"}}`

// The three request paths: doGETRetry (every affinity source), and the two
// that send their own request. Each has to recognise a quota refusal and each
// has to honour the silence that follows it.
var callPaths = []struct {
	name string
	call func(c *Client, ctx context.Context) error
}{
	{"doGETRetry", func(c *Client, ctx context.Context) error {
		_, err := c.doGETRetry(ctx, APIBase+"/me/tracks", "tok")
		return err
	}},
	{"SearchArtists", func(c *Client, ctx context.Context) error {
		_, err := c.SearchArtists(ctx, "tok", "radiohead", 10)
		return err
	}},
	{"GetMe", func(c *Client, ctx context.Context) error {
		_, err := c.GetMe(ctx, "tok")
		return err
	}},
}

// Only "reason" tells the two kinds of 429 apart, so this is the whole
// decision. Both placements are read because Spotify nests its error fields
// under "error"; a body that is not JSON, or names another reason, is an
// ordinary rate limit and must keep being retried.
func TestIsQuotaExceeded(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
		why  string
	}{
		{quotaBody, true, "Spotify's error object, reason nested under error"},
		{`{"reason":"QUOTA_EXCEEDED"}`, true, "reason at the top level"},
		{`{"error":"too_many","reason":"QUOTA_EXCEEDED"}`, true, "a string error field must not hide a top-level reason"},
		{`{"error":{"status":429,"message":"API rate limit exceeded"}}`, false, "no reason: an ordinary rate limit"},
		{`{"error":{"status":429,"reason":"RATE_LIMITED"}}`, false, "another reason is not the quota"},
		{`{"error":{"message":"QUOTA_EXCEEDED"}}`, false, "the words in a message are not the reason field"},
		{`QUOTA_EXCEEDED`, false, "not JSON at all"},
		{``, false, "empty body"},
	} {
		if got := isQuotaExceeded([]byte(tc.body)); got != tc.want {
			t.Errorf("isQuotaExceeded(%s) = %v, want %v (%s)", tc.body, got, tc.want, tc.why)
		}
	}
}

// A used-up quota returns at once: one request, no retry, no Retry-After
// sleep. The Retry-After here is a minute, so a client that slept on it would
// still be asleep when the context below expires.
func TestQuotaExceededReturnsAtOnce(t *testing.T) {
	for _, p := range callPaths {
		t.Run(p.name, func(t *testing.T) {
			wire := &scripted{status: http.StatusTooManyRequests, retryAfter: "60", body: quotaBody}
			c := NewClient(&http.Client{Transport: wire})
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			start := time.Now()
			err := p.call(c, ctx)
			if !errors.Is(err, ErrQuotaExceeded) {
				t.Fatalf("err = %v, want ErrQuotaExceeded", err)
			}
			if n := wire.calls.Load(); n != 1 {
				t.Errorf("sent %d requests, want exactly 1", n)
			}
			if d := time.Since(start); d > 500*time.Millisecond {
				t.Errorf("took %v: a quota refusal must not sleep or retry", d)
			}
		})
	}
}

// The other half of the split: a 429 with no reason is a burst limit and
// keeps today's retry policy. Without this a parser that matched every 429
// would pass the test above.
func TestPlainRateLimitStillRetries(t *testing.T) {
	for _, body := range []string{
		`{"error":{"status":429,"message":"API rate limit exceeded"}}`,
		``,
	} {
		wire := &scripted{status: http.StatusTooManyRequests, body: body}
		c := NewClient(&http.Client{Transport: wire})
		_, err := c.doGETRetry(context.Background(), APIBase+"/me/tracks", "tok")
		if err == nil || errors.Is(err, ErrQuotaExceeded) {
			t.Errorf("body %q: err = %v, want an ordinary rate-limit error", body, err)
		}
		if n := wire.calls.Load(); n != maxRetries+1 {
			t.Errorf("body %q: sent %d requests, want %d (every retry)", body, n, maxRetries+1)
		}
		if !c.QuotaExhaustedUntil().IsZero() {
			t.Errorf("body %q: a plain 429 started the quota silence", body)
		}
	}
}

// Once a call has seen the quota refusal, every call on every path fails
// without sending anything until the window passes, and then sends again.
func TestQuotaSilenceShortCircuitsThenResumes(t *testing.T) {
	for _, p := range callPaths {
		t.Run(p.name, func(t *testing.T) {
			wire := &scripted{status: http.StatusTooManyRequests, body: quotaBody}
			c := NewClient(&http.Client{Transport: wire})
			ctx := context.Background()

			if err := p.call(c, ctx); !errors.Is(err, ErrQuotaExceeded) {
				t.Fatalf("first call: err = %v, want ErrQuotaExceeded", err)
			}
			// Every path is silenced, not only the one that was refused:
			// the quota belongs to the app, not to an endpoint.
			for _, q := range callPaths {
				if err := q.call(c, ctx); !errors.Is(err, ErrQuotaExceeded) {
					t.Errorf("%s during the silence: err = %v, want ErrQuotaExceeded", q.name, err)
				}
			}
			if n := wire.calls.Load(); n != 1 {
				t.Errorf("sent %d requests, want 1: calls during the silence reached the wire", n)
			}

			// Let the window lapse (no Retry-After, so it is the hour-long
			// default; rewinding it is quicker than waiting) and answer
			// normally from now on.
			c.quota.mu.Lock()
			c.quota.until = time.Now().Add(-time.Second)
			c.quota.mu.Unlock()
			wire.status, wire.body = http.StatusOK, `{"id":"me","artists":{"items":[]}}`

			if err := p.call(c, ctx); err != nil {
				t.Errorf("after the window: err = %v, want success", err)
			}
			if n := wire.calls.Load(); n != 2 {
				t.Errorf("sent %d requests in all, want 2: the client did not resume", n)
			}
		})
	}
}

// How long the silence lasts. Retry-After is honoured as given -- the 30s
// clamp bounds a sleep, and nothing sleeps here -- and without one it is the
// conservative default. A later, shorter refusal never shortens it.
func TestQuotaWindow(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name    string
		headers []string
		want    time.Duration
	}{
		{"no Retry-After", []string{""}, DefaultQuotaBackoff},
		{"unusable Retry-After", []string{"soon"}, DefaultQuotaBackoff},
		{"seconds, not clamped", []string{"7200"}, 2 * time.Hour},
		{"HTTP-date", []string{"Thu, 10 Dec 2026 12:05:00 GMT"}, 5 * time.Minute},
		{"a shorter refusal does not shorten it", []string{"600", "60"}, 10 * time.Minute},
		{"a longer refusal extends it", []string{"60", "600"}, 10 * time.Minute},
	} {
		var c Client
		for _, h := range tc.headers {
			c.noteQuotaExceeded(h, now)
		}
		if got := c.quota.until.Sub(now); got != tc.want {
			t.Errorf("%s: window %v, want %v", tc.name, got, tc.want)
		}
	}
}

// inFlight is a slow upstream that records the most requests it ever held at
// once.
type inFlight struct {
	cur, peak atomic.Int32
	hold      time.Duration
}

func (f *inFlight) RoundTrip(r *http.Request) (*http.Response, error) {
	n := f.cur.Add(1)
	for {
		p := f.peak.Load()
		if n <= p || f.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(f.hold)
	f.cur.Add(-1)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"id":"me","artists":{"items":[]},"items":[]}`)),
		Request:    r,
	}, nil
}

// The process-wide bound holds across every request path at once, which is
// the case it exists for: a nightly fanout's hydrations, a search and a
// sign-in all in flight together.
func TestConcurrencyNeverExceedsLimit(t *testing.T) {
	for _, limit := range []int{1, 4} {
		up := &inFlight{hold: 20 * time.Millisecond}
		c := NewClientWithConcurrency(&http.Client{Transport: up}, limit)
		var wg sync.WaitGroup
		for i := 0; i < 30; i++ {
			p := callPaths[i%len(callPaths)]
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := p.call(c, context.Background()); err != nil {
					t.Errorf("%s: %v", p.name, err)
				}
			}()
		}
		wg.Wait()
		peak := up.peak.Load()
		if int(peak) > limit {
			t.Errorf("limit %d: %d requests were in flight at once", limit, peak)
		}
		// The positive control: thirty callers against a slow upstream fill
		// every slot, so a peak below the limit means the test measured
		// nothing (or the bound is tighter than configured).
		if int(peak) != limit {
			t.Errorf("limit %d: peak was only %d", limit, peak)
		}
	}
}

// A caller queued for a slot is released by its context, not left parked
// behind a slow upstream past its own deadline.
func TestWaitingForASlotRespectsContext(t *testing.T) {
	up := &inFlight{hold: time.Second}
	c := NewClientWithConcurrency(&http.Client{Transport: up}, 1)
	go func() { _, _ = c.doGETRetry(context.Background(), APIBase+"/me/tracks", "tok") }()
	for up.cur.Load() == 0 {
		time.Sleep(time.Millisecond)
	}

	for _, p := range callPaths {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		start := time.Now()
		err := p.call(c, ctx)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: err = %v, want the context's deadline", p.name, err)
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("%s: waited %v for a slot past a 50ms deadline", p.name, d)
		}
	}
}

// Zero would deadlock every call and "unlimited" is the burst this exists to
// stop, so anything below one means the default.
func TestNewClientConcurrencyDefault(t *testing.T) {
	for _, n := range []int{0, -1} {
		if got := cap(NewClientWithConcurrency(&http.Client{}, n).sem); got != DefaultMaxConcurrency {
			t.Errorf("NewClientWithConcurrency(%d) bound = %d, want %d", n, got, DefaultMaxConcurrency)
		}
	}
	if got := cap(NewClient(&http.Client{}).sem); got != DefaultMaxConcurrency {
		t.Errorf("NewClient bound = %d, want %d", got, DefaultMaxConcurrency)
	}
}
