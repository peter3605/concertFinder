package http

import (
	"encoding/json"
	"testing"
)

// The frontend decides whether to ask the browser for coordinates purely from
// is_default, so the flag has to mean exactly one thing: "the user never chose
// this". Getting it backwards in either direction is silent — a fallback that
// omits the flag strands every new user at the operator's configured city, and
// a stored location that carries it re-prompts someone who already picked.
//
// These assert the wire format rather than the handler, because the contract
// that matters is the JSON: a Go bool that never reaches the client as
// `is_default` is not a signal.

func TestFallbackLocationIsMarkedDefault(t *testing.T) {
	b, err := json.Marshal(locationDTO{
		Latitude:    40.7128,
		Longitude:   -74.0060,
		RadiusMiles: 50,
		IsDefault:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["is_default"] != true {
		t.Fatalf("fallback location must serialize is_default=true, got %v in %s", got["is_default"], b)
	}
}

func TestStoredLocationOmitsIsDefault(t *testing.T) {
	b, err := json.Marshal(locationDTO{
		Latitude:    38.8951,
		Longitude:   -77.0364,
		RadiusMiles: 50,
	})
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if _, present := got["is_default"]; present {
		t.Fatalf("a stored location must not carry is_default at all (omitempty), got %s", b)
	}
}

// first_run holds back a feed read, so it must never reach a client except
// beside is_default: a stored location that carried it would keep an
// established user waiting on a question they already answered.
func TestFirstRunIsOmittedUnlessSet(t *testing.T) {
	for _, tc := range []struct {
		name string
		dto  locationDTO
		want bool
	}{
		{"stored", locationDTO{Latitude: 38.9, Longitude: -77.0, RadiusMiles: 50}, false},
		{"fallback, scanned before", locationDTO{Latitude: 40.7, Longitude: -74.0, RadiusMiles: 50, IsDefault: true}, false},
		{"fallback, new account", locationDTO{Latitude: 40.7, Longitude: -74.0, RadiusMiles: 50, IsDefault: true, FirstRun: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.dto)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(b, &got); err != nil {
				t.Fatal(err)
			}
			v, present := got["first_run"]
			if present != tc.want || (present && v != true) {
				t.Fatalf("first_run: want present=%v, got %s", tc.want, b)
			}
		})
	}
}
