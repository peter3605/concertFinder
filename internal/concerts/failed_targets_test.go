package concerts

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/testdb"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

type stalledTransport struct{}

func (stalledTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// CF-B42: a name resolution that hits the Ticketmaster client's own timeout is
// a failed lookup, though its error matches context.DeadlineExceeded. The
// scan's context is alive, so the scan is complete and the target is reported.
func TestSearchReportsATimedOutResolutionAsFailed(t *testing.T) {
	d := SearchDeps{
		Pool:        testdb.Isolated(t, "../../migrations"),
		TM:          ticketmaster.NewClient(&http.Client{Transport: stalledTransport{}, Timeout: 20 * time.Millisecond}, "test-key"),
		CacheTTL:    time.Hour,
		Parallelism: 1,
		Failed:      NewFailedTargets(),
	}
	_, err := Search(context.Background(), d, []Target{{ID: "sp1", Name: "Geese"}},
		Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50})
	if err != nil {
		t.Fatalf("search: %v, want a complete scan", err)
	}
	if got := d.Failed.IDs(); len(got) != 1 || got[0] != "sp1" {
		t.Errorf("failed targets = %v, want [sp1]", got)
	}
}

// The other half of that rule: when the scan itself ends mid-lookup, the
// artist is skipped and the scan is incomplete, and nothing is reported failed.
func TestSearchDoesNotReportTheScansOwnDeadlineAsFailed(t *testing.T) {
	for name, target := range map[string]Target{
		"resolving": {ID: "sp1", Name: "Geese"},
		"fetching":  {ID: "tm:K1", Name: "Geese", AttractionID: "K1"},
	} {
		t.Run(name, func(t *testing.T) {
			d := SearchDeps{
				Pool:        testdb.Isolated(t, "../../migrations"),
				TM:          ticketmaster.NewClient(&http.Client{Transport: stalledTransport{}}, "test-key"),
				CacheTTL:    time.Hour,
				Parallelism: 1,
				Failed:      NewFailedTargets(),
			}
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			_, err := Search(ctx, d, []Target{target}, Location{Latitude: 38.9172, Longitude: -77.0369, RadiusMiles: 50})
			var incomplete *IncompleteError
			if !errors.As(err, &incomplete) || incomplete.SkippedArtists != 1 {
				t.Fatalf("search: %v, want an incomplete scan with one skipped artist", err)
			}
			if got := d.Failed.IDs(); len(got) != 0 {
				t.Errorf("failed targets = %v, want none", got)
			}
		})
	}
}
