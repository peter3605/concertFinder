package concerts

import (
	"math/rand"
	"reflect"
	"testing"
	"time"
)

// Merging shows that are already merged gives what merging the raw listings
// once gives, however they were grouped and ordered (CF-B43, fix round 2). The
// pool holds what one scan can: two ages of one event, two answers of one age,
// a second event ID, an unmarked listing from before this release, and the
// fallback's answer.
func TestMergingInGroupsIsTheSameAsMergingOnce(t *testing.T) {
	fallback := tmEventToConcert(listing("", "", time.Time{}), target)
	fallback.voted = false
	unmarked := listing("OLD", "", time.Time{})
	unmarked.StatusKnown = false
	all := []Concert{fallback, tmEventToConcert(unmarked, target)}
	for _, id := range []string{"SHOW", "VIP"} {
		for _, at := range []time.Time{t1, t2} {
			for _, st := range []string{"", StatusRescheduled, StatusPostponed, StatusCanceled} {
				all = append(all, tmEventToConcert(listing(id, st, at), target))
			}
		}
	}
	rng := rand.New(rand.NewSource(43)) // fixed, so a failure repeats
	seen := map[string]int{}
	for i := 0; i < 5000; i++ {
		raw := make([]Concert, 2+rng.Intn(5))
		for j := range raw {
			raw[j] = all[rng.Intn(len(all))]
		}
		want := mergeAll(raw...)
		groups := make([][]Concert, 1+rng.Intn(3))
		for _, j := range rng.Perm(len(raw)) {
			g := rng.Intn(len(groups))
			groups[g] = append(groups[g], raw[j])
		}
		var merged []Concert
		for _, g := range groups {
			if len(g) > 0 {
				merged = append(merged, mergeAll(g...))
			}
		}
		got := mergeAll(merged...)
		if got.Status != want.Status || got.voted != want.voted || !got.AsOf.Equal(want.AsOf) || !reflect.DeepEqual(got.EventIDs, want.EventIDs) {
			t.Fatalf("round %d: in groups %q %v %v %v, at once %q %v %v %v", i,
				got.Status, got.voted, got.AsOf, got.EventIDs, want.Status, want.voted, want.AsOf, want.EventIDs)
		}
		seen[want.Status]++
	}
	if len(seen) != 4 {
		t.Fatalf("the cases reached only these statuses: %v", seen)
	}
}
