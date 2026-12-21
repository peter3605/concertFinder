package ticketmaster

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// statusBody is a one-page events answer whose events carry the given
// dates.status values; code "-" omits dates.status altogether.
func statusBody(codes map[string]string) string {
	var evs []string
	for id, code := range codes {
		status := ""
		if code != "-" {
			status = fmt.Sprintf(`,"status":{"code":%q}`, code)
		}
		evs = append(evs, fmt.Sprintf(`{"id":%q,"name":"Act","url":"https://example.test/%s",`+
			`"dates":{"start":{"localDate":"2027-03-04","dateTime":"2027-03-05T03:00:00Z"},"timezone":"America/Los_Angeles"%s}}`, id, id, status))
	}
	return `{"_embedded":{"events":[` + strings.Join(evs, ",") + `]},"page":{"size":100,"totalElements":1,"totalPages":1,"number":0}}`
}

// The documented codes, the British spelling, mixed case, an unknown value and
// no value at all: each decodes as the spec says (docs/specs/show-status.md).
func TestEventStatusDecodesEveryCodeTheSpecNames(t *testing.T) {
	codes := map[string]string{
		"e-onsale": "onsale", "e-offsale": "offsale",
		"e-canceled": "canceled", "e-cancelled": "cancelled", "e-mixed": "CaNcElLeD",
		"e-postponed": "postponed", "e-rescheduled": "rescheduled", "e-upper": "POSTPONED",
		"e-unknown": "somethingnew", "e-empty": "", "e-none": "-",
	}
	c, _ := newTestAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(statusBody(codes)))
	})
	evs, _, err := c.SearchEvents(context.Background(), "att", testLat, testLng, testRadius, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := eventsByID(evs)
	for id, want := range map[string]string{
		"e-onsale": "", "e-offsale": "",
		"e-canceled": StatusCanceled, "e-cancelled": StatusCanceled, "e-mixed": StatusCanceled,
		"e-postponed": StatusPostponed, "e-rescheduled": StatusRescheduled, "e-upper": StatusPostponed,
		"e-unknown": "", "e-empty": "", "e-none": "",
	} {
		e, ok := got[id]
		if !ok {
			t.Fatalf("event %s missing", id)
		}
		if e.Status != want {
			t.Errorf("%s (%q): status = %q, want %q", id, codes[id], e.Status, want)
		}
	}
}

// A listing cached before the field existed has no Status key and must read as
// normal; a normal one adds nothing to the blob, so the cached shape is
// unchanged for shows that are simply on sale. AsOf is never serialized.
func TestEventStatusInTheCachedBlob(t *testing.T) {
	var old []Event
	if err := json.Unmarshal([]byte(`[{"ID":"e1","Name":"Act","LocalDate":"2027-03-04"}]`), &old); err != nil {
		t.Fatal(err)
	}
	if old[0].Status != "" {
		t.Errorf("a cached listing without the field reads as %q, want normal", old[0].Status)
	}
	normal, _ := json.Marshal([]Event{{ID: "e1"}})
	if strings.Contains(string(normal), "Status") || strings.Contains(string(normal), "AsOf") {
		t.Errorf("a normal show's cached blob mentions status or as-of: %s", normal)
	}
	canceled, _ := json.Marshal([]Event{{ID: "e1", Status: StatusCanceled}})
	var back []Event
	if err := json.Unmarshal(canceled, &back); err != nil || back[0].Status != StatusCanceled {
		t.Errorf("canceled does not survive the cache round trip: %v %+v", err, back)
	}
}

func TestNormalizeStatus(t *testing.T) {
	for in, want := range map[string]string{
		"canceled": StatusCanceled, "Cancelled": StatusCanceled, " postponed ": StatusPostponed,
		"RESCHEDULED": StatusRescheduled, "onsale": "", "offsale": "", "": "", "x": "",
	} {
		if got := NormalizeStatus(in); got != want {
			t.Errorf("NormalizeStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every event decoded from an answer is marked as having had its status read,
// normal ones included, and the mark survives the cache. A blob written before
// the mark existed reads as not read: it said nothing, which is not the same as
// saying normal (CF-B43, review blocker 2).
func TestEveryDecodedEventIsMarkedAsHavingItsStatusRead(t *testing.T) {
	c, _ := newTestAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(statusBody(map[string]string{"e-normal": "onsale", "e-none": "-", "e-gone": "canceled"})))
	})
	evs, _, err := c.SearchEvents(context.Background(), "att", testLat, testLng, testRadius, nil)
	if err != nil || len(evs) != 3 {
		t.Fatalf("%d events, %v", len(evs), err)
	}
	blob, err := json.Marshal(evs)
	if err != nil {
		t.Fatal(err)
	}
	var back []Event
	if err := json.Unmarshal(blob, &back); err != nil {
		t.Fatal(err)
	}
	for _, e := range back {
		if !e.StatusRead() {
			t.Errorf("%s: decoded and cached, but its status does not read as read", e.ID)
		}
	}
	var old []Event
	if err := json.Unmarshal([]byte(`[{"ID":"old","Name":"Cached by the last release"}]`), &old); err != nil || len(old) != 1 {
		t.Fatal(err)
	}
	if old[0].StatusRead() {
		t.Error("a listing cached before status existed reads as one whose status was read")
	}
}
