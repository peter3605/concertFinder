package email

import (
	"fmt"
	"html"
)

// RenderInviteApproved builds the one reply to an invite request (CF-B38):
// the operator approved it, and this carries the code and a link that opens
// the sign-up with it filled in.
//
// It carries no List-Unsubscribe, like RenderSignIn: it answers something the
// person asked for, once, and is sent only when a human approves the request.
// Every interpolated value is HTML-escaped; the link and code are built from
// the database, but the escaping is not allowed to depend on that.
func RenderInviteApproved(to, link, code string) Message {
	text := fmt.Sprintf(`You asked for an invite to ConcertFinder. Here it is.

Create your account: %s

Or enter this code on the Create an account tab, on the website or in the iPhone app: %s

The invite works once and expires in 30 days. If you did not ask for this, you can ignore this email; you won't get another.
`, link, code)
	body := fmt.Sprintf(`<!doctype html>
<html><body style="font-family:-apple-system,Helvetica,Arial,sans-serif;max-width:520px;margin:2rem auto;line-height:1.5;color:#222">
<p>You asked for an invite to ConcertFinder. Here it is.</p>
<p><a href="%s" style="display:inline-block;padding:0.6rem 1.1rem;border-radius:6px;background:#1db954;color:#fff;text-decoration:none">Create your account</a></p>
<p>Or enter this code on the Create an account tab, on the website or in the iPhone app: <strong style="font-size:1.3em;letter-spacing:0.15em">%s</strong></p>
<p style="color:#666;font-size:0.9em">The invite works once and expires in 30 days. If you did not ask for this, you can ignore this email; you won't get another.</p>
</body></html>`, html.EscapeString(link), html.EscapeString(code))
	return Message{To: to, Subject: "Your ConcertFinder invite", Text: text, HTML: body}
}
