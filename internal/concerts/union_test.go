package concerts

import "testing"

func TestUnionSnapshotsKeepsFirstSeenKeysAndFirstRefs(t *testing.T) {
	keys, refs, err := UnionSnapshots([]SnapshotPart{
		{DedupKeys: []string{"a", "b"}, ArtistRefs: []byte(`{"a":{"id":"home-a"},"b":{"id":"home-b"}}`)},
		{DedupKeys: []string{"b", "c"}, ArtistRefs: []byte(`{"b":{"id":"city-b"},"c":{"id":"city-c"}}`)},
		{DedupKeys: nil, ArtistRefs: nil},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(keys); got != 3 || keys[0] != "a" || keys[1] != "b" || keys[2] != "c" {
		t.Errorf("keys = %v", keys)
	}
	if refs["b"].ID != "home-b" || refs["c"].ID != "city-c" {
		t.Errorf("refs = %+v, want the first part's for b", refs)
	}
	if _, _, err := UnionSnapshots([]SnapshotPart{{ArtistRefs: []byte(`{`)}}); err == nil {
		t.Error("a corrupt ref set must be an error")
	}
}
