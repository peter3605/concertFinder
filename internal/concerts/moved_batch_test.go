package concerts

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
)

// countCandidateLookups counts statements that look up move candidates.
type countCandidateLookups struct{ n atomic.Int32 }

func (c *countCandidateLookups) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "tm_event_ids &&") {
		c.n.Add(1)
	}
	return ctx
}
func (c *countCandidateLookups) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A genre scan stores hundreds of rows inside the persist budget the snapshot
// write still needs, so finding moved shows is one lookup for the batch and
// not one per row (CF-B43, review "Should fix" 1). Every show in the batch still
// finds its own old day, and artists sharing one festival ID are not mixed.
func TestApplyMovesLooksUpCandidatesOncePerBatch(t *testing.T) {
	e := newMovedEnv(t)
	const n = 6
	u := e.user()
	var olds, news []Concert
	festival := uid("FEST")
	for i := 0; i < n; i++ {
		artist := "Act " + string(rune('A'+i))
		id := uid("EV")
		o := show(artist, "2027-03-04", "", t1, id, festival)
		olds = append(olds, o)
		news = append(news, show(artist, "2027-04-04", "", t2, id, festival))
	}
	e.store(olds...)
	e.save(u, olds[0])
	e.save(u, olds[3])

	cfg := e.pool.Config().Copy()
	counter := &countCandidateLookups{}
	cfg.ConnConfig.Tracer = counter
	counted, err := pgxpool.NewWithConfig(e.ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer counted.Close()

	rows := make([]db.ConcertRow, len(news))
	for i, c := range news {
		rows[i], err = RowOf(c, t3)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := db.UpsertConcerts(e.ctx, e.pool, rows); err != nil {
		t.Fatal(err)
	}
	ApplyMoves(e.ctx, counted, rows)

	if got := counter.n.Load(); got != 1 {
		t.Errorf("%d candidate lookups for %d rows, want 1", got, n)
	}
	for i := range olds {
		if e.row(olds[i]).supersededBy != news[i].DedupKey {
			t.Errorf("act %d: old row superseded_by = %q, want its own new day", i, e.row(olds[i]).supersededBy)
		}
	}
	saves := e.saves(u)
	if len(saves) != 2 || saves[news[0].DedupKey] != "2027-03-04" || saves[news[3].DedupKey] != "2027-03-04" {
		t.Errorf("saves after the batch = %v, want only the two acts saved, each on its new day", saves)
	}
}
