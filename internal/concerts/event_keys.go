package concerts

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
)

// eventKeyFillBatch is how many rows one step reads and writes. Small, so the
// fill holds no long statement against a table scans are writing to.
const eventKeyFillBatch = 500

const (
	// eventKeyFillTries is how many times one batch is attempted. A database
	// that is down or a pool that is closed would otherwise be retried forever.
	eventKeyFillTries = 3
)

// eventKeyFillWait is the pause between attempts. A variable so a test need not
// wait seconds for a closed pool.
var eventKeyFillWait = 2 * time.Second

// eventKeyStore is what the fill reads and writes; the database in production.
type eventKeyStore interface {
	Keyless(ctx context.Context, after string, limit int) ([]db.KeylessConcert, error)
	Set(ctx context.Context, keys map[string]string) error
}

type poolStore struct{ pool *pgxpool.Pool }

func (p poolStore) Keyless(ctx context.Context, after string, limit int) ([]db.KeylessConcert, error) {
	return db.ConcertsWithoutEventKey(ctx, p.pool, after, limit)
}

func (p poolStore) Set(ctx context.Context, keys map[string]string) error {
	return db.SetEventKeys(ctx, p.pool, keys)
}

// FillEventKeys gives every stored show without an event key one (CF-B45a,
// docs/specs/share-page.md): rows written before migration 0034, or by the
// release before it. SQL cannot reproduce Normalize, so it is done here.
//
// Idempotent: it only touches rows with no key, so a second run finds nothing,
// and it computes the same key RowOf stores for the same body. A body that does
// not decode is skipped and stays without one. It returns how many rows it
// keyed.
//
// A batch that fails to write is tried eventKeyFillTries times with a short wait
// that the context cancels; after that it is logged and left for the next start,
// and the fill goes on to the next batch. A read that keeps failing ends it,
// since there is no later batch to find.
func FillEventKeys(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	return fillEventKeys(ctx, poolStore{pool}, eventKeyFillWait)
}

func fillEventKeys(ctx context.Context, store eventKeyStore, wait time.Duration) (int, error) {
	filled, after := 0, ""
	for {
		var batch []db.KeylessConcert
		err := retry(ctx, wait, func() (err error) {
			batch, err = store.Keyless(ctx, after, eventKeyFillBatch)
			return err
		})
		if err != nil {
			return filled, err
		}
		if len(batch) == 0 {
			return filled, nil
		}
		after = batch[len(batch)-1].DedupKey
		keys := make(map[string]string, len(batch))
		for _, row := range batch {
			var c Concert
			if err := json.Unmarshal(row.Data, &c); err != nil || c.Venue == "" && c.City == "" && c.LocalDate == "" && c.Date.IsZero() {
				continue
			}
			keys[row.DedupKey] = EventKey(c.LocalDay(), c.Venue, c.City)
		}
		if err := retry(ctx, wait, func() error { return store.Set(ctx, keys) }); err != nil {
			if ctx.Err() != nil {
				return filled, ctx.Err()
			}
			slog.Warn("event key fill: a batch failed and is left for the next start",
				"rows", len(keys), "tries", eventKeyFillTries, "err", err)
			continue
		}
		filled += len(keys)
	}
}

// retry runs f up to eventKeyFillTries times, waiting between attempts and
// giving up the moment the context ends.
func retry(ctx context.Context, wait time.Duration, f func() error) error {
	var err error
	for try := 1; try <= eventKeyFillTries; try++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = f(); err == nil {
			return nil
		}
		if try == eventKeyFillTries {
			break
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
	return err
}

// FillEventKeysInBackground is what the server runs at start. A failure is
// logged and never stops the server (CFI-11): until it finishes, an old show's
// link answers "not listed anymore".
func FillEventKeysInBackground(ctx context.Context, pool *pgxpool.Pool) {
	go fillAndLog(ctx, pool)
}

// fillAndLog is the whole of what the goroutine does: it returns on any error
// and never exits the process.
func fillAndLog(ctx context.Context, pool *pgxpool.Pool) {
	n, err := FillEventKeys(ctx, pool)
	if err != nil {
		slog.Warn("event key fill failed; old shows are not shareable until it runs again", "err", err, "filled", n)
		return
	}
	slog.Info("event key fill finished", "filled", n)
}
