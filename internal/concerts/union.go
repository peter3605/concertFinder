package concerts

import "sort"

// SnapshotPart is what the union needs of one stored snapshot: its ordered
// dedup keys and this viewer's artist refs for them (as stored, JSON).
type SnapshotPart struct {
	DedupKeys  []string
	ArtistRefs []byte
}

// UnionSnapshots is the one place several snapshots of one viewer become one
// list, shared by the feed and the digest so the two cannot disagree about
// which artist a show carries (CF-B47b). Keys keep first-seen order and are
// not repeated; refs are merged first part wins, and every part is this
// viewer's own (CFI-5). The caller leaves out snapshots that do not exist.
func UnionSnapshots(parts []SnapshotPart) ([]string, ArtistRefs, error) {
	var (
		keys []string
		seen = map[string]bool{}
		refs = ArtistRefs{}
	)
	for _, p := range parts {
		for _, k := range p.DedupKeys {
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
		r, err := DecodeArtistRefs(p.ArtistRefs)
		if err != nil {
			return nil, nil, err
		}
		for k, v := range r {
			if _, ok := refs[k]; !ok {
				refs[k] = v
			}
		}
	}
	return keys, refs, nil
}

// OrderUnion puts an assembled union in date order. One snapshot is already
// in date order; the union of several is not, so it is sorted, stably.
func OrderUnion(all []Concert, parts int) {
	if parts > 1 {
		sort.SliceStable(all, func(i, j int) bool { return all[i].Date.Before(all[j].Date) })
	}
}
