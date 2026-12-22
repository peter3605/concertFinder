package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/db"
)

// The answer is complete at the moment the deferred work is handed over, so
// a slow lookup cannot delay it whatever the runner does.
func TestInviteRequestAnswerIsWrittenBeforeWorkIsHandedOver(t *testing.T) {
	rec := httptest.NewRecorder()
	handed := false
	h := &InviteRequestHandler{InviteRequired: true, Background: func(func()) {
		handed = true
		if rec.Code != http.StatusAccepted || strings.TrimSpace(rec.Body.String()) != `{"status":"received"}` {
			t.Errorf("at hand-over the answer was %d %q, want the finished 202", rec.Code, rec.Body.String())
		}
	}}
	r := chi.NewRouter()
	h.Mount(r, NewInviteRequestLimiter())
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/invite-requests", strings.NewReader(`{"email":"later@example.com"}`)))
	if !handed {
		t.Fatal("no work was handed to Background")
	}
}

// Several submissions of one address at the same moment leave one row.
func TestInviteRequestConcurrentRepeatsLeaveOneRow(t *testing.T) {
	e := newIREnv(t, true)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if rec := e.askAddr(t, "same@example.com"); rec.Code != http.StatusAccepted {
				t.Errorf("ask = %d", rec.Code)
			}
		})
	}
	wg.Wait()
	if n := e.rowCount(t); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
}

// A browser tab closed during the send must not cancel the mail or leave the
// request pending behind a mail that went.
func TestApprovalSurvivesTheRequestBeingCancelledDuringTheSend(t *testing.T) {
	e := newIREnv(t, true)
	id := e.requestIDFor(t, "closedtab@example.com")
	e.sender.entered = make(chan struct{})
	e.sender.release = make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/admin/invite-requests/"+id+"/approve", nil).WithContext(ctx)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: e.token})
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.admin.ServeHTTP(httptest.NewRecorder(), req)
	}()
	<-e.sender.entered
	// Mid-send, a dismissal is refused rather than racing the mail.
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/dismiss"); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "in_progress") {
		t.Errorf("dismiss during the send = %d %q, want 409 in_progress", rec.Code, rec.Body.String())
	}
	cancel()
	close(e.sender.release)
	<-done
	if e.status(t, id) != "approved" || e.sender.count() != 1 {
		t.Errorf("status = %s, mails = %d; want approved and 1", e.status(t, id), e.sender.count())
	}
}

// A retry never mails a code that would be refused: one disabled or expired
// since the failed send is replaced. An abandoned lease reuses the good one.
func TestApprovalRetryReplacesOnlyAnUnusableCode(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, sql string
		codes     int
	}{
		{"disabled", `UPDATE invite_codes SET disabled_at = now() WHERE note = $1`, 2},
		{"expired", `UPDATE invite_codes SET expires_at = now() - interval '1 day' WHERE note = $1`, 2},
		{"abandoned lease", `UPDATE invite_requests SET send_claimed_at = now() - interval '3 minutes' WHERE $1 <> ''`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newIREnv(t, true)
			id := e.requestIDFor(t, "again@example.com")
			e.sender.err = errors.New("down")
			e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve")
			if _, err := e.pool.Exec(ctx, tc.sql, db.InviteRequestCodeNote); err != nil {
				t.Fatal(err)
			}
			e.sender.err = nil
			if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve"); rec.Code != http.StatusOK {
				t.Fatalf("retry = %d %q", rec.Code, rec.Body.String())
			}
			if n := e.codeCount(t); n != tc.codes {
				t.Errorf("codes = %d, want %d", n, tc.codes)
			}
			var code string
			var usable bool
			if err := e.pool.QueryRow(ctx, `SELECT c.code, c.disabled_at IS NULL AND c.expires_at > now()
				FROM invite_requests r JOIN invite_codes c ON c.code = r.invite_code WHERE r.id = $1`, id).Scan(&code, &usable); err != nil {
				t.Fatal(err)
			}
			if !usable || e.sender.count() != 1 || !strings.Contains(e.sender.sent[0].Text, code) {
				t.Errorf("usable = %v, mails = %d; want one mail carrying the usable code", usable, e.sender.count())
			}
		})
	}
}
