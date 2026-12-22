package jobs

import (
	"context"
	"slices"
	"testing"
)

// Genre picks count as something to scan too: an account with no artist pick
// that disconnects mid-scan keeps nothing, and its next scan rebuilds from the
// genre listing alone, with no Spotify artist ID (CF-B50).
func TestGenreOnlyAccountRebuildsAfterADisconnectMidScan(t *testing.T) {
	e := newDisconnectEnv(t, true)
	e.exec(`DELETE FROM user_artist_picks WHERE user_id = $1`, e.u)
	e.exec(`INSERT INTO user_genre_picks (user_id, genre_id, name) VALUES ($1, 'G1', 'Rock')`, e.u)

	if err := e.scan(func(context.CancelFunc) { e.disconnect() }); err != nil {
		t.Fatalf("Work = %v, want nil", err)
	}
	e.assertNothingLeft()

	if err := e.scan(nil); err != nil {
		t.Fatalf("next scan: %v", err)
	}
	if got := e.refIDs(); !slices.Equal(got, []string{"tm:K1"}) {
		t.Errorf("artist refs after the rebuild = %v, want only tm:K1", got)
	}
}
