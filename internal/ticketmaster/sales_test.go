package ticketmaster

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// When tickets go on sale (CF-B44, docs/specs/on-sale.md "Source").

// salesEvent decodes one event whose "sales" member is the given JSON; "" omits it.
func salesEvent(t *testing.T, sales string) Event {
	t.Helper()
	member := ""
	if sales != "" {
		member = `,"sales":` + sales
	}
	body := `{"_embedded":{"events":[{"id":"e1","name":"Act","url":"https://example.test/e1",` +
		`"dates":{"start":{"localDate":"2027-03-04"},"timezone":"America/New_York"}` + member + `}]},` +
		`"page":{"size":100,"totalElements":1,"totalPages":1,"number":0}}`
	c, _ := newTestAPI(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
	evs, _, err := c.SearchEvents(context.Background(), "att", testLat, testLng, testRadius, nil)
	if err != nil || len(evs) != 1 {
		t.Fatalf("%d events, %v", len(evs), err)
	}
	return evs[0]
}

func TestPublicOnSaleIsDecodedOrUnknown(t *testing.T) {
	want := time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		sales string
		want  time.Time
	}{
		"a normal start":      {`{"public":{"startDateTime":"2027-01-09T15:00:00Z","startTBD":false}}`, want},
		"an offset, as UTC":   {`{"public":{"startDateTime":"2027-01-09T10:00:00-05:00"}}`, want},
		"startTBD":            {`{"public":{"startDateTime":"2027-01-09T15:00:00Z","startTBD":true}}`, time.Time{}},
		"startTBA":            {`{"public":{"startDateTime":"2027-01-09T15:00:00Z","startTBA":true}}`, time.Time{}},
		"no sales":            {"", time.Time{}},
		"no start":            {`{"public":{}}`, time.Time{}},
		"sales is null":       {`null`, time.Time{}},
		"null members":        {`{"public":{"startDateTime":null,"startTBD":null},"presales":null}`, time.Time{}},
		"unparseable":         {`{"public":{"startDateTime":"January 9"}}`, time.Time{}},
		"a 1900 placeholder":  {`{"public":{"startDateTime":"1900-01-01T06:00:00Z"}}`, time.Time{}},
		"the last odd year":   {`{"public":{"startDateTime":"1999-12-31T23:59:59Z"}}`, time.Time{}},
		"the first real year": {`{"public":{"startDateTime":"2000-01-01T00:00:00Z"}}`, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)},
	} {
		t.Run(name, func(t *testing.T) {
			e := salesEvent(t, tc.sales)
			if !e.PublicStart.Equal(tc.want) || (!e.PublicStart.IsZero() && e.PublicStart.Location() != time.UTC) {
				t.Errorf("PublicStart = %v, want %v", e.PublicStart, tc.want)
			}
			if e.Timezone != "America/New_York" {
				t.Errorf("Timezone = %q", e.Timezone)
			}
		})
	}
}

func TestPresalesAreDecodedWithoutCodesDescriptionsOrLinks(t *testing.T) {
	long := strings.Repeat("é", 100)
	e := salesEvent(t, `{"presales":[
		{"name":"  Artist Presale  ","startDateTime":"2027-01-07T15:00:00Z","endDateTime":"2027-01-08T03:00:00Z",
		 "description":"SECRETDESC","url":"https://secret.example/SECRETURL"},
		{"startDateTime":"2027-01-08T15:00:00Z"},
		{"name":"Use CODE TOUR27","startDateTime":"2027-01-08T16:00:00Z"},
		{"name":"Password: sesame","startDateTime":"2027-01-08T17:00:00Z"},
		{"name":"`+long+`","startDateTime":"nonsense","endDateTime":"1900-01-01T00:00:00Z"}]}`)
	if len(e.Presales) != 5 {
		t.Fatalf("presales = %+v", e.Presales)
	}
	first := e.Presales[0]
	if first.Name != "Artist Presale" || !first.Start.Equal(time.Date(2027, 1, 7, 15, 0, 0, 0, time.UTC)) ||
		!first.End.Equal(time.Date(2027, 1, 8, 3, 0, 0, 0, time.UTC)) {
		t.Errorf("named presale = %+v", first)
	}
	for i := 1; i <= 3; i++ {
		if p := e.Presales[i]; p.Name != "" || p.Start.IsZero() {
			t.Errorf("presale %d = %+v, want it kept with no name", i, p)
		}
	}
	last := e.Presales[4]
	if len([]rune(last.Name)) != 80 || !last.Start.IsZero() || !last.End.IsZero() {
		t.Errorf("long presale = %+v", last)
	}
	blob, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"SECRET", "TOUR27", "sesame", "description"} {
		if strings.Contains(string(blob), banned) {
			t.Errorf("the decoded event holds %q: %s", banned, blob)
		}
	}
	var back Event
	if err := json.Unmarshal(blob, &back); err != nil || len(back.Presales) != 5 || back.Presales[0] != first {
		t.Errorf("presales do not survive the cache: %v %+v", err, back.Presales)
	}
}

// Nothing is added to the cached blob of a show with no sales, and a blob from
// before the fields existed reads as unknown.
func TestSalesAreOmittedFromTheCachedBlobWhenEmpty(t *testing.T) {
	blob, _ := json.Marshal(Event{ID: "e1"})
	for _, key := range []string{"PublicStart", "Presales", "Timezone"} {
		if strings.Contains(string(blob), key) {
			t.Errorf("an empty %s is written: %s", key, blob)
		}
	}
	var old Event
	if err := json.Unmarshal([]byte(`{"ID":"e1","StatusKnown":true}`), &old); err != nil {
		t.Fatal(err)
	}
	if !old.PublicStart.IsZero() || old.Presales != nil || old.Timezone != "" {
		t.Errorf("old listing = %+v", old)
	}
}
