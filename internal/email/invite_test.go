package email

import (
	"strings"
	"testing"
)

// The preview address and code are placeholders: example.com, and a code
// shaped like one but never minted (CFI-6).
const (
	invitePreviewLink = "https://concertfinder.app/login?invite=CF-ABCD-EFGH"
	invitePreviewCode = "CF-ABCD-EFGH"
)

// TestInviteApprovedPreview keeps the committed previews in step with the
// renderer. Regenerate with: go test ./internal/email -run Preview -update
func TestInviteApprovedPreview(t *testing.T) {
	m := RenderInviteApproved("someone@example.com", invitePreviewLink, invitePreviewCode)
	golden(t, "invite_approved_preview.html", m.HTML)
	golden(t, "invite_approved_preview.txt", "Subject: "+m.Subject+"\n\n"+m.Text)
	if m.Subject != "Your ConcertFinder invite" {
		t.Errorf("subject = %q", m.Subject)
	}
	for _, want := range []string{invitePreviewLink, invitePreviewCode} {
		if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
			t.Errorf("both bodies must contain %q", want)
		}
	}
}

func TestInviteApprovedEscapesHostileValues(t *testing.T) {
	m := RenderInviteApproved(`"><script>x</script>@example.com`,
		`https://example.com/?a="><script>alert(1)</script>`, `<img src=x onerror=alert(1)>`)
	for _, bad := range []string{"<script>", "<img src=x"} {
		if strings.Contains(m.HTML, bad) {
			t.Errorf("HTML contains unescaped %q", bad)
		}
	}
	if !strings.Contains(m.HTML, "&lt;img src=x") {
		t.Error("the hostile code should appear escaped")
	}
	if strings.Contains(m.HTML, "List-Unsubscribe") {
		t.Error("a transactional reply carries no unsubscribe header")
	}
}
