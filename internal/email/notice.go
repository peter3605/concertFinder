package email

import (
	"fmt"
	"strings"

	"github.com/peterho/concertfinder/internal/concerts"
)

// NoticeEntry is one change to a show the recipient saved: its kind
// (db.NoticeCanceled or db.NoticePostponed, spelled as the status) and the
// show, grouped as the feed groups it.
type NoticeEntry struct {
	Kind  string
	Event concerts.Event
}

// Words people read in a notice (CF-B43, docs/specs/show-status.md "Notices").
const (
	canceledAdvice  = "Check your tickets with the seller about a refund."
	postponedAdvice = "No new date yet as far as we know. Tickets are usually still valid; check with the seller."
)

func noticeAdvice(kind string) string {
	if kind == concerts.StatusCanceled {
		return canceledAdvice
	}
	return postponedAdvice
}

// RenderShowNotices builds the one email that tells a person about changes to
// shows they saved: one entry per show with its label, day, venue and the
// event page link, and what to do about tickets. entries must not be empty.
//
// A link to the event page, never a "Get tickets" button: a canceled show has
// nothing to buy and a postponed one has no date to buy for.
func RenderShowNotices(to Audience, entries []NoticeEntry) Message {
	subject := "Changes to " + fmt.Sprint(len(entries)) + " shows you saved"
	intro := fmt.Sprintf("%d shows you saved have changed.", len(entries))
	if len(entries) == 1 {
		e := entries[0]
		subject = fmt.Sprintf("%s: %s on %s", concerts.StatusLabel(e.Kind), actsLine(e.Event.Acts), e.Event.LocalDayTime().Format("Mon, Jan 2"))
		intro = fmt.Sprintf("A show you saved has been %s.", strings.ToLower(concerts.StatusLabel(e.Kind)))
	}
	l := layout{
		to:       to,
		subject:  subject,
		title:    "A show you saved has changed",
		intro:    intro,
		notices:  entries,
		footnote: "You get this because alerts are on and you saved these shows.",
	}
	if len(entries) > 1 {
		l.title = "Shows you saved have changed"
	}
	l.preheader = subject
	return Message{To: to.Email, Subject: subject, Text: l.text(), HTML: l.html(), UnsubscribeURL: to.UnsubscribeURL}
}

func eventPageURL(e concerts.Event) string {
	if primary, _, ok := ticketLinks(e.Links); ok {
		return primary.URL
	}
	return ""
}

func (l layout) noticesText(b *strings.Builder) {
	for _, n := range l.notices {
		e := n.Event
		fmt.Fprintf(b, "%s — %s — %s\n", concerts.StatusLabel(n.Kind), actsLine(e.Acts), e.LocalDayTime().Format("Mon Jan 2"))
		fmt.Fprintf(b, "  %s\n", place(e))
		fmt.Fprintf(b, "  %s\n", noticeAdvice(n.Kind))
		if u := eventPageURL(e); u != "" {
			fmt.Fprintf(b, "  Event page: %s\n", u)
		}
		b.WriteString("\n")
	}
}

func (l layout) noticesHTML(b *strings.Builder) {
	for _, n := range l.notices {
		e := n.Event
		day := e.LocalDayTime()
		fmt.Fprintf(b, `<tr><td style="padding:12px 0 0"><table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" class="cd" style="background:%s;border:1px solid %s;border-radius:12px">`+
			`<tr><td class="cdp" style="padding:16px">`, cCard, cBorder)
		fmt.Fprintf(b, `<div class="tx" style="font-size:13px;font-weight:700;letter-spacing:.06em;text-transform:uppercase;color:%s">%s</div>`, cText, esc(concerts.StatusLabel(n.Kind)))
		fmt.Fprintf(b, `<div class="tx" style="font-size:17px;font-weight:700;color:%s;padding-top:4px">%s</div>`, cText, esc(actsLine(e.Acts)))
		fmt.Fprintf(b, `<div class="mu" style="font-size:14px;color:%s;padding-top:2px">%s · %s</div>`, cMuted, esc(day.Format("Mon, Jan 2")), esc(place(e)))
		fmt.Fprintf(b, `<div class="tx" style="font-size:14px;color:%s;padding-top:8px">%s</div>`, cText, esc(noticeAdvice(n.Kind)))
		if u := eventPageURL(e); u != "" {
			fmt.Fprintf(b, `<div style="padding-top:10px"><a class="ln" href="%s" style="color:%s;font-size:14px;text-decoration:underline">Event page</a></div>`, esc(u), cReason)
		}
		b.WriteString(`</td></tr></table></td></tr>`)
	}
}
