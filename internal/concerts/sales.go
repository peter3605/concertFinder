package concerts

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/peterho/concertfinder/internal/ticketmaster"
)

// When tickets go on sale (CF-B44, docs/specs/on-sale.md). A fact about the
// event, so like Status it lives in the shared row (CFI-1). It is never an
// input to DedupKey or EventKey (CFI-8).

// Sales is the `sales` object in a row body and on an Event. Times are UTC.
type Sales struct {
	PublicStart time.Time `json:"public_start,omitzero"`
	Presales    []Presale `json:"presales,omitempty"`
	// Timezone is the venue's IANA name, for showing the times.
	Timezone string `json:"timezone,omitempty"`
}

// Presale is a sale that comes before the public one.
type Presale struct {
	Name  string    `json:"name,omitempty"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end,omitzero"`
}

// maxPresales is how many presales a show keeps, the earliest ones.
const maxPresales = 10

// saleSource is one listing, or one act, that may say when tickets go on sale.
type saleSource struct {
	status string
	sales  *Sales
}

// listingSales is what one Ticketmaster listing says, under the same rules as
// a merge of several.
func listingSales(e ticketmaster.Event) *Sales {
	s := &Sales{PublicStart: e.PublicStart, Timezone: e.Timezone}
	for _, p := range e.Presales {
		s.Presales = append(s.Presales, Presale{Name: p.Name, Start: p.Start, End: p.End})
	}
	return mergeSales([]saleSource{{e.Status, s}})
}

// mergeSales combines what several listings or acts say. Canceled ones are left
// out unless all are; the public start is the earliest known; presales are the
// union without duplicates, sorted, without those that start at or after the
// public start, and cut at maxPresales. The result does not depend on the order
// of the input, and merging merged results gives what one merge would. It
// returns nil when there is no public start and no presale.
func mergeSales(in []saleSource) *Sales {
	allCanceled := true
	for _, s := range in {
		allCanceled = allCanceled && s.status == StatusCanceled
	}
	type key struct {
		name       string
		start, end int64
	}
	var public time.Time
	publicZone := ""
	presales := map[key]Presale{}
	zones := map[key]string{}
	for _, src := range in {
		s := src.sales
		if s == nil || (src.status == StatusCanceled && !allCanceled) {
			continue
		}
		if at := s.PublicStart; !at.IsZero() {
			switch {
			case public.IsZero() || at.Before(public):
				public, publicZone = at, s.Timezone
			case at.Equal(public):
				publicZone = firstZone(publicZone, s.Timezone)
			}
		}
		for _, p := range s.Presales {
			if p.Start.IsZero() {
				continue
			}
			k := key{p.Name, p.Start.UnixNano(), p.End.UnixNano()}
			presales[k] = p
			zones[k] = firstZone(zones[k], s.Timezone)
		}
	}
	keys := make([]key, 0, len(presales))
	for k, p := range presales {
		if public.IsZero() || p.Start.Before(public) {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := presales[keys[i]], presales[keys[j]]
		if !a.Start.Equal(b.Start) {
			return a.Start.Before(b.Start)
		}
		if !a.End.Equal(b.End) {
			return a.End.Before(b.End)
		}
		return a.Name < b.Name
	})
	if len(keys) > maxPresales {
		keys = keys[:maxPresales]
	}
	if public.IsZero() && len(keys) == 0 {
		return nil
	}
	out := &Sales{PublicStart: public, Timezone: publicZone}
	for _, k := range keys {
		out.Presales = append(out.Presales, presales[k])
	}
	if out.Timezone == "" && len(keys) > 0 {
		out.Timezone = zones[keys[0]]
	}
	return out
}

// firstZone picks between two timezone names independently of their order.
func firstZone(a, b string) string {
	if a == "" || (b != "" && b < a) {
		return b
	}
	return a
}

// salesOrder is an arbitrary but fixed ordering key, to settle two answers
// about one event given at the same instant. An empty one sorts last.
func salesOrder(s *Sales) string {
	if s == nil {
		s = &Sales{}
	}
	b, _ := json.Marshal(s)
	return string(b)
}
