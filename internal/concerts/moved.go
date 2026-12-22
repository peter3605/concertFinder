package concerts

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/db"
)

// Recognising a moved show (CF-B43, docs/specs/show-status.md "Moved show").
//
// The venue day is half of DedupKey, so when Ticketmaster moves a show the new
// date is a new row and every save of the old one is stranded on a date that
// no longer happens. Ticketmaster lists the same event ID on both days, so the
// stored row that carries the same ID on another day is the old date of the
// new one. The key's inputs do not change (CFI-8); the old row is pointed at
// the new one and the saves follow.

// RowOf is the row a scan stores for a concert: the shared body, and what
// Ticketmaster said about the show and when. A show no Ticketmaster listing
// vouches for (the fallback chain's), and one built only from listings cached
// before this release, has no time: the row stores null, the oldest answer
// there is, so any Ticketmaster listing may fill it and none of them looks like
// a change (spec "Storing a scan"). The clock is not read for it.
func RowOf(c Concert) (db.ConcertRow, error) {
	body, err := EncodeSharedRow(c)
	if err != nil {
		return db.ConcertRow{}, err
	}
	var onSale time.Time
	if c.Sales != nil {
		onSale = c.Sales.PublicStart
	}
	return db.ConcertRow{
		OnSaleAt: onSale,
		DedupKey: c.DedupKey, Data: body, EventDate: c.Date,
		Status: c.Status, AsOf: c.AsOf, TMEventIDs: c.EventIDs, TMLineup: c.Lineup,
		EventKey:  EventKey(c.LocalDay(), c.Venue, c.City),
		ArtistKey: ArtistKeyOf(c), LocalDay: c.LocalDay(), NoListing: len(c.EventIDs) == 0,
	}, nil
}

// ArtistKeyOf is the normalized artist name a move compares: the same
// normalization the dedup key is built from.
func ArtistKeyOf(c Concert) string { return Normalize(c.Artist.Name) }

// isMoveOf reports whether the incoming row x is the new date of the stored
// row y: the same artist (one festival ID covers many artists, so the ID alone
// would mix them), every one of y's event IDs among x's (a partial overlap is
// two different things) and at least one of them, a different venue day, and
// an answer from Ticketmaster newer than y's (nil is the oldest there is).
func isMoveOf(x db.ConcertRow, y db.MoveCandidate, yArtistKey, yDay string) bool {
	if x.ArtistKey == "" || x.ArtistKey != yArtistKey {
		return false
	}
	if x.AsOf.IsZero() { // an answer with no time is not newer than anything
		return false
	}
	if len(y.TMEventIDs) == 0 || x.LocalDay == yDay || x.DedupKey == y.DedupKey {
		return false
	}
	have := make(map[string]struct{}, len(x.TMEventIDs))
	for _, id := range x.TMEventIDs {
		have[id] = struct{}{}
	}
	for _, id := range y.TMEventIDs {
		if _, ok := have[id]; !ok {
			return false
		}
	}
	return y.AsOf == nil || x.AsOf.After(*y.AsOf)
}

// ApplyMoves runs after a scan's rows are stored. For each row carrying
// Ticketmaster event IDs it looks for the stored row it replaces and, for each
// one found, points that row at the new one and moves its saves
// (db.MoveSaves). Rows without IDs (the fallback chain's) are never part of a
// move.
//
// Best effort, and logged rather than returned: the scan's results are already
// stored, and the next scan sees the same pair and tries again, since the old
// row is replaced only once the move has been made.
func ApplyMoves(ctx context.Context, pool *pgxpool.Pool, rows []db.ConcertRow) {
	// One lookup for the whole batch: a genre scan stores hundreds of rows, and
	// this runs inside the persist budget the snapshot write still needs.
	seen := map[string]struct{}{}
	var ids []string
	for _, x := range rows {
		for _, id := range x.TMEventIDs {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	cands, err := db.MoveCandidates(ctx, pool, ids)
	if err != nil {
		slog.Warn("moved shows: candidate lookup failed", "err", err)
		return
	}
	// Each candidate is decoded once, however many rows share its IDs.
	type cand struct {
		db.MoveCandidate
		artistKey, day string
	}
	var decoded []cand
	for _, y := range cands {
		var yc Concert
		if err := json.Unmarshal(y.Data, &yc); err != nil {
			continue
		}
		decoded = append(decoded, cand{y, ArtistKeyOf(yc), yc.LocalDay()})
	}
	moved := map[string]struct{}{}
	for _, x := range rows {
		if len(x.TMEventIDs) == 0 {
			continue
		}
		for _, y := range decoded {
			if _, done := moved[y.DedupKey]; done {
				continue
			}
			if !isMoveOf(x, y.MoveCandidate, y.artistKey, y.day) {
				continue
			}
			if err := db.MoveSaves(ctx, pool, y.DedupKey, x.DedupKey, y.day, x.AsOf); err != nil {
				slog.Warn("moved shows: moving saves failed", "err", err)
				continue
			}
			moved[y.DedupKey] = struct{}{}
			slog.Info("show moved to another day; saves followed", "from", y.DedupKey, "to", x.DedupKey)
		}
	}
}
