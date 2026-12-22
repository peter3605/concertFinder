package jobs

import (
	"net/http"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/rate"
	"github.com/peterho/concertfinder/internal/ticketmaster"
)

type countingTM struct {
	next  http.RoundTripper
	calls int
}

func (c *countingTM) RoundTrip(r *http.Request) (*http.Response, error) {
	c.calls++
	return c.next.RoundTrip(r)
}

// A scan whose write is skipped pays for the calls it made and hands the rest
// of its block back, to the person and to the shared allowance (CFI-4, CF-B49).
func TestSkippedScanReleasesItsUnspentQuota(t *testing.T) {
	e := newRemovedCityEnv(t, true)
	// A genre reserves a permit for every page it may need, and this one has a
	// single page, so there is something to hand back.
	if ok, err := db.AddGenrePick(e.ctx, e.pool, e.u, db.GenrePick{GenreID: "KnvZfZ7vAvE", Name: "Jazz"}); err != nil || !ok {
		t.Fatalf("genre pick: %v %v", ok, err)
	}
	wire := &countingTM{next: oneShowTM{day: future(1)}}
	tm := ticketmaster.NewClient(&http.Client{Transport: wire}, "test")
	reserved := 0
	w := &ScanConcertsWorker{
		Pool:   e.pool,
		Ledger: &rate.Ledger{Pool: e.pool, Caps: rate.Caps{Ticketmaster: 700, TicketmasterAccount: 5000}},
		Deps: func() concerts.SearchDeps {
			reserved = e.count(`SELECT COALESCE(sum(count), 0) FROM rate_ledger_account`)
			e.remove()
			return concerts.SearchDeps{Pool: e.pool, TM: tm, CacheTTL: time.Hour, Parallelism: 1}
		},
	}
	if err := w.Work(e.ctx, &river.Job[ScanConcertsArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   ScanConcertsArgs{UserID: e.u, Latitude: e.loc.Latitude, Longitude: e.loc.Longitude, RadiusMiles: e.loc.RadiusMiles},
	}); err != nil {
		t.Fatal(err)
	}
	if e.hasSnapshot(e.u, e.loc) {
		t.Error("a removed city has a snapshot")
	}
	if wire.calls == 0 || reserved <= wire.calls {
		t.Fatalf("setup: reserved %d, calls %d; want a block larger than the calls made", reserved, wire.calls)
	}
	for _, table := range []string{"rate_ledger", "rate_ledger_account"} {
		if n := e.count(`SELECT COALESCE(sum(count), 0) FROM ` + table); n != wire.calls {
			t.Errorf("%s = %d after the scan, want the %d calls made", table, n, wire.calls)
		}
	}
}
