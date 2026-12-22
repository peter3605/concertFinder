package email

import (
	"strings"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
)

// The on-sale reminder (CF-B44b, docs/specs/on-sale.md "Reminders").

func onSaleShow(artist, day string, at time.Time, zone string) concerts.Concert {
	c := concerts.Concert{
		Artist: concerts.ArtistRef{Name: artist}, Date: time.Date(2027, 3, 5, 3, 0, 0, 0, time.UTC),
		LocalDate: day, Venue: "Brooklyn Steel", City: "Brooklyn", State: "NY",
		Sales: &concerts.Sales{PublicStart: at, Timezone: zone},
		Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/s1"}},
	}
	c.DedupKey = concerts.DedupKey(artist, c.LocalDay(), c.Venue, c.City)
	return c
}

func onSaleFixture() []concerts.Event {
	return concerts.GroupEvents([]concerts.Concert{
		onSaleShow("Wet Leg", "2027-03-04", time.Date(2027, 1, 8, 15, 0, 0, 0, time.UTC), "America/New_York"),
		onSaleShow("Snail Mail", "2027-04-10", time.Date(2027, 1, 8, 18, 0, 0, 0, time.UTC), "America/Los_Angeles"),
	})
}

func TestOnSaleReminderPreview(t *testing.T) {
	events := onSaleFixture()
	one := RenderOnSaleReminder(previewAudience, events[:1])
	many := RenderOnSaleReminder(previewAudience, events)
	golden(t, "onsale_preview.html", many.HTML)
	golden(t, "onsale_preview.txt", "Subject: "+many.Subject+"\n\n"+many.Text)
	golden(t, "onsale_single_preview.txt", "Subject: "+one.Subject+"\n\n"+one.Text)

	if one.Subject != "On sale Fri, Jan 8: Wet Leg" || many.Subject != "2 shows go on sale soon" {
		t.Errorf("subjects = %q / %q", one.Subject, many.Subject)
	}
	for name, m := range map[string]Message{"one": one, "many": many} {
		for _, want := range []string{
			"Tickets go on sale Fri, Jan 8, 10:00 AM EST", "Event page", "https://www.ticketmaster.com/event/s1",
			"Brooklyn Steel", "You get this because alerts are on and you saved the show or get alerts for the artist.",
			previewAudience.UnsubscribeURL, "Unsubscribe",
		} {
			if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
				t.Errorf("%s: both bodies must contain %q", name, want)
			}
		}
		if m.UnsubscribeURL != previewAudience.UnsubscribeURL {
			t.Errorf("%s: unsubscribe URL = %q", name, m.UnsubscribeURL)
		}
		h := parseHeaders(t, buildMIME("notify@example.com", m))
		if h.Get("List-Unsubscribe") != "<"+previewAudience.UnsubscribeURL+">" || h.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" {
			t.Errorf("%s: headers = %v", name, h)
		}
	}
}

func TestOnSaleTimeReadsInTheVenuesZone(t *testing.T) {
	for _, tc := range []struct {
		name string
		at   time.Time
		zone string
		want string
	}{
		{"winter", time.Date(2027, 1, 8, 15, 0, 0, 0, time.UTC), "America/New_York", "Fri, Jan 8, 10:00 AM EST"},
		{"summer", time.Date(2027, 7, 9, 14, 0, 0, 0, time.UTC), "America/New_York", "Fri, Jul 9, 10:00 AM EDT"},
		{"across the day line", time.Date(2027, 1, 9, 3, 0, 0, 0, time.UTC), "America/Los_Angeles", "Fri, Jan 8, 7:00 PM PST"},
		{"no zone", time.Date(2027, 1, 9, 3, 0, 0, 0, time.UTC), "", "Sat, Jan 9, 3:00 AM UTC"},
		{"unknown zone", time.Date(2027, 7, 9, 14, 0, 0, 0, time.UTC), "Mars/Olympus", "Fri, Jul 9, 2:00 PM UTC"},
		{"the server's zone", time.Date(2027, 7, 9, 14, 0, 0, 0, time.UTC), "Local", "Fri, Jul 9, 2:00 PM UTC"},
	} {
		e := concerts.GroupEvents([]concerts.Concert{onSaleShow("A", "2027-09-01", tc.at, tc.zone)})[0]
		if got := OnSaleTime(e); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Names are Ticketmaster's: escaped in HTML, and unable to add a header.
func TestOnSaleReminderWithAHostileName(t *testing.T) {
	at := time.Date(2027, 1, 8, 15, 0, 0, 0, time.UTC)
	c := onSaleShow("<script>x</script>\r\nBcc: someone", "2027-03-04", at, "America/New_York")
	c.Venue = `The "Room" <b>`
	m := RenderOnSaleReminder(previewAudience, concerts.GroupEvents([]concerts.Concert{c}))
	for _, bad := range []string{"<script>", "<b>"} {
		if strings.Contains(m.HTML, bad) {
			t.Errorf("HTML carries %q unescaped", bad)
		}
	}
	if !strings.Contains(m.HTML, "&lt;script&gt;") {
		t.Error("the name is missing from the HTML")
	}
	h := parseHeaders(t, buildMIME("notify@example.com", m))
	if h.Get("Bcc") != "" || !strings.Contains(h.Get("Subject"), "Bcc: someone") {
		t.Errorf("headers = %v", h)
	}
}
