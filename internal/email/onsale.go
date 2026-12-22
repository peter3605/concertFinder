package email

import (
	"fmt"
	"strings"
	"time"

	"github.com/peterho/concertfinder/internal/concerts"
)

// The reminder that tickets are about to go on sale (CF-B44b;
// docs/specs/on-sale.md "Reminders"). Only the public on-sale is announced.

// SaleZone is the venue's zone for showing an on-sale time: UTC, which reads
// "UTC", when there is none or it is not one this build knows.
func SaleZone(name string) *time.Location {
	// "Local" loads, as the server's own zone, which says nothing about a venue.
	if name == "" || name == "Local" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// onSaleAt is the event's public on-sale on the venue's clock.
func onSaleAt(e concerts.Event) time.Time {
	if e.Sales == nil {
		return time.Time{}
	}
	return e.Sales.PublicStart.In(SaleZone(e.Sales.Timezone))
}

// OnSaleTime reads "Fri, Jan 9, 10:00 AM EST".
func OnSaleTime(e concerts.Event) string { return onSaleAt(e).Format("Mon, Jan 2, 3:04 PM MST") }

// RenderOnSaleReminder builds the one email about shows going on sale: one
// entry per event with its acts, day, place, on-sale time and event page link.
// Every event must carry Sales with a PublicStart, and there must be one.
func RenderOnSaleReminder(to Audience, events []concerts.Event) Message {
	subject := fmt.Sprintf("%d shows go on sale soon", len(events))
	title, intro := "Tickets go on sale soon", subject+"."
	if len(events) == 1 {
		e := events[0]
		subject = fmt.Sprintf("On sale %s: %s", onSaleAt(e).Format("Mon, Jan 2"), actsLine(e.Acts))
		intro = "A show goes on sale soon."
	}
	l := layout{
		to:        to,
		subject:   subject,
		preheader: subject,
		title:     title,
		intro:     intro,
		onSales:   events,
		footnote:  "You get this because alerts are on and you saved the show or get alerts for the artist.",
	}
	return Message{To: to.Email, Subject: subject, Text: l.text(), HTML: l.html(), UnsubscribeURL: to.UnsubscribeURL}
}

func (l layout) onSalesText(b *strings.Builder) {
	for _, e := range l.onSales {
		fmt.Fprintf(b, "%s — %s\n", actsLine(e.Acts), e.LocalDayTime().Format("Mon, Jan 2"))
		fmt.Fprintf(b, "  %s\n", place(e))
		fmt.Fprintf(b, "  Tickets go on sale %s\n", OnSaleTime(e))
		if u := eventPageURL(e); u != "" {
			fmt.Fprintf(b, "  Event page: %s\n", u)
		}
		b.WriteString("\n")
	}
}

func (l layout) onSalesHTML(b *strings.Builder) {
	for _, e := range l.onSales {
		fmt.Fprintf(b, `<tr><td style="padding:12px 0 0"><table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="cd" style="background:%s;border:1px solid %s;border-radius:12px">`+
			`<tr><td class="cdp" style="padding:16px">`, cCard, cBorder)
		fmt.Fprintf(b, `<div class="tx" style="font-size:17px;font-weight:700;color:%s">%s</div>`, cText, esc(actsLine(e.Acts)))
		fmt.Fprintf(b, `<div class="mu" style="font-size:14px;color:%s;padding-top:2px">%s · %s</div>`, cMuted, esc(e.LocalDayTime().Format("Mon, Jan 2")), esc(place(e)))
		fmt.Fprintf(b, `<div class="tx" style="font-size:14px;font-weight:700;color:%s;padding-top:8px">Tickets go on sale %s</div>`, cText, esc(OnSaleTime(e)))
		if u := eventPageURL(e); u != "" {
			fmt.Fprintf(b, `<div style="padding-top:10px"><a class="ln" href="%s" style="color:%s;font-size:14px;text-decoration:underline">Event page</a></div>`, esc(u), cReason)
		}
		b.WriteString(`</td></tr></table></td></tr>`)
	}
}
