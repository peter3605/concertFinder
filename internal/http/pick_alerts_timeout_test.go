package http

import (
	"net/http"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// hangingTransport never answers: each request ends only when its own context
// does, which is what http.Client.Timeout does to a stalled upstream.
type hangingTransport struct{}

func (hangingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// A stalled Ticketmaster is a failed lookup like a 500. The client's own
// timeout satisfies errors.Is(err, context.DeadlineExceeded) while the scan's
// context is still alive, so it must not be taken for the scan ending: the
// scan is complete, and the artist was not searched.
func TestTimedOutLookupIsNotCoveredByACompleteScan(t *testing.T) {
	e := newCoverageEnv(t, nil)
	e.stub.set(func() { e.stub.shows = map[string][]tmShow{"K8vGEESE": {e.show("Geese", 20)}} })
	e.pick("K8vGEESE", time.Hour)
	e.bell("K8vGEESE")

	working := e.w
	stalled := ticketmaster.NewClient(&http.Client{Transport: hangingTransport{}, Timeout: 20 * time.Millisecond}, "test-key")
	e.w = picksScanWorker(e.pool, stalled, nil)
	e.w.River = working.River
	e.scan()
	if got := e.failedArtists(); len(got) != 1 || got[0] != "tm:K8vGEESE" { // also asserts the snapshot is complete
		t.Errorf("failed_artists = %v, want [tm:K8vGEESE]", got)
	}
	if n := e.baselines(); n != 0 {
		t.Errorf("baselines after a timed-out lookup = %d, want 0", n)
	}

	e.w = working
	e.scan()
	if n := e.jobs(); n != 0 {
		t.Errorf("the first full scan announced an already listed show (%d jobs)", n)
	}
}
