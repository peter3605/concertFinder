package email

import (
	"strings"
	"testing"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
)

// Status in the mail (CF-B43): a labelled show says so in the digest and the
// alert, and the notice email carries an event page link and no ticket button.

func statusFixture(status string) []concerts.Concert {
	c := concerts.Concert{
		Artist: concerts.ArtistRef{ID: "sp-1", Name: "Wet Leg"}, Date: time.Date(2027, 3, 5, 3, 0, 0, 0, time.UTC),
		LocalDate: "2027-03-04", Venue: "Brooklyn Steel", City: "Brooklyn", State: "NY", Status: status,
		Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/s1"}},
	}
	c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	return []concerts.Concert{c}
}

func TestDigestAndAlertLabelAPostponedOrRescheduledShow(t *testing.T) {
	for status, label := range map[string]string{concerts.StatusPostponed: "Postponed", concerts.StatusRescheduled: "Rescheduled"} {
		cs := statusFixture(status)
		d := RenderDigest(previewAudience, cs, 0, nil)
		i := RenderInstantNotify(previewAudience, cs)
		for name, m := range map[string]Message{"digest": d, "alert": i} {
			if !strings.Contains(m.Text, label) || !strings.Contains(m.HTML, label) {
				t.Errorf("%s for a %s show lacks the label %q", name, status, label)
			}
		}
	}
	// A normal show carries no label.
	for _, w := range []string{"Postponed", "Rescheduled", "Canceled"} {
		if m := RenderDigest(previewAudience, statusFixture(""), 0, nil); strings.Contains(m.Text, w) || strings.Contains(m.HTML, w) {
			t.Errorf("a normal show reads %q", w)
		}
	}
}

func noticeEntries(t *testing.T) []NoticeEntry {
	t.Helper()
	cs := statusFixture(concerts.StatusCanceled)
	second := statusFixture(concerts.StatusPostponed)
	second[0].Artist.Name = "Snail Mail"
	second[0].LocalDate = "2027-04-10"
	second[0].Date = time.Date(2027, 4, 11, 1, 0, 0, 0, time.UTC)
	second[0].DedupKey = concerts.DedupKey("Snail Mail", "2027-04-10", "Brooklyn Steel", "Brooklyn")
	second[0].Links = []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://www.ticketmaster.com/event/s2"}}
	return []NoticeEntry{
		{Kind: concerts.StatusCanceled, Event: concerts.GroupEvents(cs)[0]},
		{Kind: concerts.StatusPostponed, Event: concerts.GroupEvents(second)[0]},
	}
}

func TestShowNoticePreview(t *testing.T) {
	entries := noticeEntries(t)
	one := RenderShowNotices(previewAudience, entries[:1])
	many := RenderShowNotices(previewAudience, entries)
	golden(t, "notice_preview.html", many.HTML)
	golden(t, "notice_preview.txt", "Subject: "+many.Subject+"\n\n"+many.Text)
	golden(t, "notice_single_preview.txt", "Subject: "+one.Subject+"\n\n"+one.Text)

	if one.Subject != "Canceled: Wet Leg on Thu, Mar 4" || many.Subject != "Changes to 2 shows you saved" {
		t.Errorf("subjects = %q / %q", one.Subject, many.Subject)
	}
	for name, m := range map[string]Message{"one": one, "many": many} {
		for _, want := range []string{"https://www.ticketmaster.com/event/s1", "Brooklyn Steel", previewAudience.UnsubscribeURL} {
			if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
				t.Errorf("%s: both bodies must contain %q", name, want)
			}
		}
		if strings.Contains(strings.ToLower(m.HTML+m.Text), "get tickets") {
			t.Errorf("%s: a notice offers a ticket button", name)
		}
		if !strings.Contains(m.Text, canceledAdvice) {
			t.Errorf("%s: no refund advice", name)
		}
	}
	if !strings.Contains(many.Text, postponedAdvice) {
		t.Error("postponed advice missing")
	}
}
