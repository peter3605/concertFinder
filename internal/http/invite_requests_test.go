package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/email"
	"github.com/peterho/concertfinder/internal/testdb"
)

// Invite requests (CF-B38). Every test gets a database of its own: several
// read whole tables, and the janitor and deletion tests count rows.

type fakeInviteSender struct {
	mu   sync.Mutex
	sent []email.Message
	err  error
	// entered/release hold a send open so a test can run a second approval
	// while the first is inside it.
	entered chan struct{}
	release chan struct{}
}

func (f *fakeInviteSender) Send(_ context.Context, m email.Message) error {
	if f.entered != nil {
		f.entered <- struct{}{}
		<-f.release
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, m)
	return nil
}

func (f *fakeInviteSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func runInline(f func()) { f() }

type irEnv struct {
	pool   *pgxpool.Pool
	public chi.Router
	admin  chi.Router
	sender *fakeInviteSender
	token  string
}

func newIREnv(t *testing.T, inviteRequired bool) *irEnv {
	t.Helper()
	pool := testdb.Isolated(t, "../../migrations")
	sender := &fakeInviteSender{}
	pub := chi.NewRouter()
	(&InviteRequestHandler{Pool: pool, InviteRequired: inviteRequired, Background: runInline}).
		Mount(pub, auth.NewIPRateLimit(1000, 1000)) // the real bucket is tested on its own
	adm := chi.NewRouter()
	limiter := auth.NewUserRateLimit(1000, 1000)
	adm.Route("/admin", func(r chi.Router) {
		r.Use(auth.RequireUser(pool))
		(&AdminHandler{Pool: pool, Sender: sender, SiteBaseURL: "https://site.example"}).Mount(r, limiter, limiter)
	})
	_, token := newSignedInUser(t, pool, true)
	return &irEnv{pool: pool, public: pub, admin: adm, sender: sender, token: token}
}

func (e *irEnv) ask(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/invite-requests", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.public.ServeHTTP(rec, req)
	return rec
}

func (e *irEnv) askAddr(t *testing.T, addr string) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"email": addr})
	return e.ask(t, string(b))
}

func (e *irEnv) adminDo(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, e.admin, method, path, e.token)
}

func (e *irEnv) rowCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM invite_requests`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *irEnv) codeCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM invite_codes WHERE note = $1`,
		db.InviteRequestCodeNote).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// requestIDFor asks, and returns the new row's id.
func (e *irEnv) requestIDFor(t *testing.T, addr string) string {
	t.Helper()
	if rec := e.askAddr(t, addr); rec.Code != http.StatusAccepted {
		t.Fatalf("ask = %d", rec.Code)
	}
	var id string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT id::text FROM invite_requests WHERE email = $1 AND status = 'pending'`, addr).Scan(&id); err != nil {
		t.Fatalf("find request: %v", err)
	}
	return id
}

func (e *irEnv) status(t *testing.T, id string) string {
	t.Helper()
	var s string
	if err := e.pool.QueryRow(context.Background(), `SELECT status FROM invite_requests WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func logCapture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestInviteRequestNewAddressWritesOneLowercasedRowAndRepeatKeepsIt(t *testing.T) {
	e := newIREnv(t, true)
	rec := e.askAddr(t, "New.Person@Example.COM")
	if rec.Code != http.StatusAccepted || strings.TrimSpace(rec.Body.String()) != `{"status":"received"}` {
		t.Fatalf("ask = %d %q", rec.Code, rec.Body.String())
	}
	var email, status string
	var created time.Time
	if err := e.pool.QueryRow(context.Background(),
		`SELECT email, status, created_at FROM invite_requests`).Scan(&email, &status, &created); err != nil {
		t.Fatalf("one row expected: %v", err)
	}
	if email != "new.person@example.com" || status != "pending" {
		t.Fatalf("row = %q %q", email, status)
	}
	again := e.askAddr(t, "NEW.person@example.com")
	if again.Code != rec.Code || again.Body.String() != rec.Body.String() {
		t.Errorf("repeat answered %d %q, first %d %q", again.Code, again.Body.String(), rec.Code, rec.Body.String())
	}
	var n int
	var created2 time.Time
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*), min(created_at) FROM invite_requests`).Scan(&n, &created2); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !created2.Equal(created) {
		t.Errorf("rows = %d, created_at moved %v -> %v", n, created, created2)
	}
}

func TestInviteRequestWritesNothingAndAnswersTheSame(t *testing.T) {
	ctx := context.Background()
	t.Run("known email identity", func(t *testing.T) {
		e := newIREnv(t, true)
		fresh := e.askAddr(t, "stranger@example.com")
		if _, err := e.pool.Exec(ctx, `DELETE FROM invite_requests`); err != nil {
			t.Fatal(err)
		}
		uid := uuid.New()
		if _, err := e.pool.Exec(ctx, `INSERT INTO users (id, display_name, encrypted_refresh_token, refresh_token_nonce)
			VALUES ($1, 'Known', ''::bytea, ''::bytea)`, uid); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(ctx, `INSERT INTO user_identities (provider, subject, user_id) VALUES ('email', 'known@example.com', $1)`, uid); err != nil {
			t.Fatal(err)
		}
		rec := e.askAddr(t, "Known@example.com")
		if rec.Code != fresh.Code || rec.Body.String() != fresh.Body.String() {
			t.Errorf("known address answered %d %q, new one %d %q", rec.Code, rec.Body.String(), fresh.Code, fresh.Body.String())
		}
		if n := e.rowCount(t); n != 0 {
			t.Errorf("rows = %d, want 0", n)
		}
	})
	t.Run("gate off", func(t *testing.T) {
		e := newIREnv(t, false)
		rec := e.askAddr(t, "someone@example.com")
		if rec.Code != http.StatusAccepted || strings.TrimSpace(rec.Body.String()) != `{"status":"received"}` {
			t.Errorf("ask = %d %q", rec.Code, rec.Body.String())
		}
		if n := e.rowCount(t); n != 0 {
			t.Errorf("rows = %d, want 0", n)
		}
	})
	t.Run("500 pending", func(t *testing.T) {
		e := newIREnv(t, true)
		if _, err := e.pool.Exec(ctx, `INSERT INTO invite_requests (email) SELECT 'p' || g || '@example.com' FROM generate_series(1, $1) g`,
			db.MaxPendingInviteRequests); err != nil {
			t.Fatal(err)
		}
		logs := logCapture(t)
		rec := e.askAddr(t, "late@example.com")
		if rec.Code != http.StatusAccepted || strings.TrimSpace(rec.Body.String()) != `{"status":"received"}` {
			t.Errorf("ask = %d %q", rec.Code, rec.Body.String())
		}
		if n := e.rowCount(t); n != db.MaxPendingInviteRequests {
			t.Errorf("rows = %d, want %d", n, db.MaxPendingInviteRequests)
		}
		if !strings.Contains(logs.String(), "too many pending") {
			t.Errorf("a dropped request should warn; logs: %s", logs.String())
		}
	})
}

func TestInviteRequestSendsNoMailAndRefusesBadInput(t *testing.T) {
	e := newIREnv(t, true)
	if rec := e.askAddr(t, "ok@example.com"); rec.Code != http.StatusAccepted {
		t.Fatalf("ask = %d", rec.Code)
	}
	// The public handler has no sender at all; the one the admin routes use
	// stays untouched by a submission.
	if e.sender.count() != 0 {
		t.Errorf("submitting sent %d mails", e.sender.count())
	}
	for _, body := range []string{`{"email":"not an address"}`, `{"email":""}`, `{`, `[]`, `{"email":"Name <a@example.com>"}`} {
		if rec := e.ask(t, body); rec.Code != http.StatusBadRequest {
			t.Errorf("body %q = %d, want 400", body, rec.Code)
		}
	}
	big := `{"email":"` + strings.Repeat("a", 5000) + `@example.com"}`
	if rec := e.ask(t, big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body = %d, want 413", rec.Code)
	}
	if n := e.rowCount(t); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
}

func TestInviteRequestSixthQuickRequestIsLimited(t *testing.T) {
	e := newIREnv(t, true)
	r := chi.NewRouter()
	(&InviteRequestHandler{Pool: e.pool, InviteRequired: true, Background: runInline}).Mount(r, NewInviteRequestLimiter())
	post := func(addr string) int {
		req := httptest.NewRequest(http.MethodPost, "/invite-requests", strings.NewReader(`{"email":"`+addr+`"}`))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 1; i <= 5; i++ {
		if code := post("a" + string(rune('0'+i)) + "@example.com"); code != http.StatusAccepted {
			t.Fatalf("request %d = %d", i, code)
		}
	}
	if code := post("a6@example.com"); code != http.StatusTooManyRequests {
		t.Fatalf("sixth = %d, want 429", code)
	}
}

func TestInviteRequestAnswersBeforeTheBackgroundWorkRuns(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	var held func()
	h := &InviteRequestHandler{Pool: pool, InviteRequired: true, Background: func(f func()) { held = f }}
	r := chi.NewRouter()
	h.Mount(r, NewInviteRequestLimiter())
	req := httptest.NewRequest(http.MethodPost, "/invite-requests", strings.NewReader(`{"email":"later@example.com"}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("ask = %d", rec.Code)
	}
	if held == nil {
		t.Fatal("the lookup and write were not deferred")
	}
	count := func() int {
		var n int
		_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM invite_requests`).Scan(&n)
		return n
	}
	if count() != 0 {
		t.Fatal("the row was written before the answer")
	}
	held()
	if count() != 1 {
		t.Fatal("the held work did not write the row")
	}
}

func TestInviteRequestPathsNeverLogTheAddress(t *testing.T) {
	logs := logCapture(t)
	e := newIREnv(t, true)
	const addr = "Quoted.Name@Example.com"
	lower := strings.ToLower(addr)

	// submit paths: new, repeat, known identity, full table
	e.askAddr(t, addr)
	e.askAddr(t, addr)
	ctx := context.Background()
	uid := uuid.New()
	_, _ = e.pool.Exec(ctx, `INSERT INTO users (id, display_name, encrypted_refresh_token, refresh_token_nonce) VALUES ($1,'K',''::bytea,''::bytea)`, uid)
	_, _ = e.pool.Exec(ctx, `INSERT INTO user_identities (provider, subject, user_id) VALUES ('email','known.log@example.com',$1)`, uid)
	e.askAddr(t, "known.log@example.com")
	_, _ = e.pool.Exec(ctx, `INSERT INTO invite_requests (email) SELECT 'p' || g || '@example.com' FROM generate_series(1, $1) g`, db.MaxPendingInviteRequests)
	e.askAddr(t, "overflow.log@example.com")

	// approve path with a send error that quotes the recipient, in two cases
	_, _ = e.pool.Exec(ctx, `DELETE FROM invite_requests WHERE email LIKE 'p%'`)
	id := e.requestIDFor(t, lower)
	e.sender.err = errors.New("550 5.1.1 <" + addr + ">: user unknown for " + lower)
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve"); rec.Code != http.StatusBadGateway {
		t.Fatalf("approve = %d, want 502", rec.Code)
	}
	e.sender.err = nil
	e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve")
	e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/dismiss")

	out := strings.ToLower(logs.String())
	for _, bad := range []string{lower, "known.log@", "overflow.log@"} {
		if strings.Contains(out, bad) {
			t.Errorf("logs contain %q:\n%s", bad, logs.String())
		}
	}
	if !strings.Contains(logs.String(), "[address]") {
		t.Errorf("the failed send should be logged with the address stripped:\n%s", logs.String())
	}
}

func TestAdminListsPendingRequestsOldestFirst(t *testing.T) {
	e := newIREnv(t, true)
	ctx := context.Background()
	for i, row := range []struct{ addr, status string }{
		{"newest@example.com", "pending"}, {"oldest@example.com", "pending"}, {"done@example.com", "approved"}, {"no@example.com", "dismissed"},
	} {
		_, err := e.pool.Exec(ctx, `INSERT INTO invite_requests (email, status, created_at, decided_at)
			VALUES ($1, $2, now() - make_interval(hours => $3), CASE WHEN $2 = 'pending' THEN NULL ELSE now() END)`,
			row.addr, row.status, 10-i*2)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(ctx, `UPDATE invite_requests SET created_at = now() - interval '5 days' WHERE email = 'oldest@example.com'`); err != nil {
		t.Fatal(err)
	}
	rec := e.adminDo(t, http.MethodGet, "/admin/invite-requests")
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list = %d, cache-control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	var got struct {
		Requests []adminInviteRequest `json:"requests"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Requests) != 2 || got.Requests[0].Email != "oldest@example.com" || got.Requests[1].Email != "newest@example.com" {
		t.Fatalf("list = %+v", got.Requests)
	}
	if got.Requests[0].CodeMinted {
		t.Error("code_minted should be false before any approval")
	}
}

func TestApproveMintsOneOrdinaryCodeAndMailsIt(t *testing.T) {
	e := newIREnv(t, true)
	id := e.requestIDFor(t, "asker@example.com")
	rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"approved"}` {
		t.Fatalf("approve = %d %q", rec.Code, rec.Body.String())
	}
	if e.sender.count() != 1 {
		t.Fatalf("mails = %d, want 1", e.sender.count())
	}
	m := e.sender.sent[0]
	var c db.InviteCode
	row := e.pool.QueryRow(context.Background(),
		`SELECT code, note, max_redemptions, redemptions, expires_at, disabled_at, created_at, spotify FROM invite_codes WHERE note = $1`, db.InviteRequestCodeNote)
	if err := row.Scan(&c.Code, &c.Note, &c.MaxRedemptions, &c.Redemptions, &c.ExpiresAt, &c.DisabledAt, &c.CreatedAt, &c.Spotify); err != nil {
		t.Fatalf("one minted code expected: %v", err)
	}
	if c.MaxRedemptions != 1 || c.Spotify || c.DisabledAt != nil || c.ExpiresAt == nil {
		t.Errorf("code = %+v", c)
	}
	if d := time.Until(*c.ExpiresAt); d < 29*24*time.Hour || d > 31*24*time.Hour {
		t.Errorf("expires in %v, want about 30 days", d)
	}
	if strings.Contains(c.Note, "@") {
		t.Errorf("note %q holds an address", c.Note)
	}
	if m.To != "asker@example.com" || m.Subject != "Your ConcertFinder invite" ||
		!strings.Contains(m.Text, c.Code) || !strings.Contains(m.HTML, c.Code) ||
		!strings.Contains(m.Text, "https://site.example/login?invite="+c.Code) {
		t.Errorf("mail = %+v", m)
	}
	var status string
	var decided *time.Time
	if err := e.pool.QueryRow(context.Background(),
		`SELECT status, decided_at FROM invite_requests WHERE id = $1`, id).Scan(&status, &decided); err != nil {
		t.Fatal(err)
	}
	if status != "approved" || decided == nil {
		t.Errorf("row = %q %v", status, decided)
	}
}

func TestApproveTwiceMintsAndSendsOnce(t *testing.T) {
	t.Run("in sequence", func(t *testing.T) {
		e := newIREnv(t, true)
		id := e.requestIDFor(t, "twice@example.com")
		for i := 0; i < 2; i++ {
			if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve"); rec.Code != http.StatusOK {
				t.Fatalf("approve %d = %d", i, rec.Code)
			}
		}
		if e.codeCount(t) != 1 || e.sender.count() != 1 {
			t.Errorf("codes = %d, mails = %d, want 1 and 1", e.codeCount(t), e.sender.count())
		}
	})
	t.Run("at once", func(t *testing.T) {
		e := newIREnv(t, true)
		id := e.requestIDFor(t, "race@example.com")
		e.sender.entered = make(chan struct{})
		e.sender.release = make(chan struct{})
		first := make(chan int)
		go func() {
			first <- e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve").Code
		}()
		<-e.sender.entered // the first approval is inside its send
		second := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve")
		if second.Code != http.StatusConflict || !strings.Contains(second.Body.String(), "in_progress") {
			t.Errorf("second = %d %q, want 409 in_progress", second.Code, second.Body.String())
		}
		close(e.sender.release)
		if code := <-first; code != http.StatusOK {
			t.Errorf("first = %d", code)
		}
		if e.codeCount(t) != 1 || e.sender.count() != 1 {
			t.Errorf("codes = %d, mails = %d, want 1 and 1", e.codeCount(t), e.sender.count())
		}
	})
}

func TestFailedSendKeepsTheRequestPendingAndRetriesTheSameCode(t *testing.T) {
	ctx := context.Background()
	e := newIREnv(t, true)
	id := e.requestIDFor(t, "flaky@example.com")
	e.sender.err = errors.New("connection refused")
	rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "send_failed") {
		t.Fatalf("approve = %d %q", rec.Code, rec.Body.String())
	}
	if e.status(t, id) != "pending" {
		t.Fatal("a failed send must leave the request pending")
	}
	var list struct {
		Requests []adminInviteRequest `json:"requests"`
	}
	_ = json.Unmarshal(e.adminDo(t, http.MethodGet, "/admin/invite-requests").Body.Bytes(), &list)
	if len(list.Requests) != 1 || !list.Requests[0].CodeMinted {
		t.Fatalf("list = %+v, want one request with code_minted", list.Requests)
	}
	var code string
	if err := e.pool.QueryRow(ctx, `SELECT invite_code FROM invite_requests WHERE id = $1`, id).Scan(&code); err != nil {
		t.Fatal(err)
	}

	// The code was minted days ago; a retry moves its expiry to 30 days out.
	if _, err := e.pool.Exec(ctx, `UPDATE invite_codes SET expires_at = now() + interval '1 day' WHERE code = $1`, code); err != nil {
		t.Fatal(err)
	}
	e.sender.err = nil
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve"); rec.Code != http.StatusOK {
		t.Fatalf("retry = %d", rec.Code)
	}
	var daysLeft float64
	if err := e.pool.QueryRow(ctx, `SELECT extract(epoch FROM expires_at - now()) / 86400 FROM invite_codes WHERE code = $1`, code).Scan(&daysLeft); err != nil || daysLeft < 29.9 {
		t.Errorf("expiry after retry = %.2f days (%v), want about 30", daysLeft, err)
	}
	if e.sender.count() != 1 || !strings.Contains(e.sender.sent[0].Text, code) || e.codeCount(t) != 1 {
		t.Errorf("retry sent %d mails, codes = %d; want the same code once", e.sender.count(), e.codeCount(t))
	}

	t.Run("redeemed meanwhile", func(t *testing.T) {
		e := newIREnv(t, true)
		id := e.requestIDFor(t, "used@example.com")
		e.sender.err = errors.New("timeout after the mail went")
		e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve")
		if _, err := e.pool.Exec(ctx, `UPDATE invite_codes SET redemptions = 1 WHERE note = $1`, db.InviteRequestCodeNote); err != nil {
			t.Fatal(err)
		}
		e.sender.err = nil
		if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve"); rec.Code != http.StatusOK {
			t.Fatalf("approve = %d", rec.Code)
		}
		if e.sender.count() != 0 || e.codeCount(t) != 1 || e.status(t, id) != "approved" {
			t.Errorf("mails = %d, codes = %d, status = %s", e.sender.count(), e.codeCount(t), e.status(t, id))
		}
	})
}

func TestApprovalLeaseOlderThanTwoMinutesDoesNotBlock(t *testing.T) {
	ctx := context.Background()
	e := newIREnv(t, true)
	young := e.requestIDFor(t, "young@example.com")
	old := e.requestIDFor(t, "old@example.com")
	if _, err := e.pool.Exec(ctx, `UPDATE invite_requests SET send_claimed_at = now() - interval '30 seconds' WHERE id = $1`, young); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE invite_requests SET send_claimed_at = now() - interval '3 minutes' WHERE id = $1`, old); err != nil {
		t.Fatal(err)
	}
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+young+"/approve"); rec.Code != http.StatusConflict {
		t.Errorf("young lease = %d, want 409", rec.Code)
	}
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+old+"/approve"); rec.Code != http.StatusOK {
		t.Errorf("stale lease = %d, want 200", rec.Code)
	}
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+young+"/dismiss"); rec.Code != http.StatusConflict {
		t.Errorf("dismiss under a young lease = %d, want 409", rec.Code)
	}
}

func TestDismissSendsNothingAndDisablesAnUnfinishedCode(t *testing.T) {
	ctx := context.Background()
	e := newIREnv(t, true)

	plain := e.requestIDFor(t, "plain@example.com")
	rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+plain+"/dismiss")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"dismissed"}` {
		t.Fatalf("dismiss = %d %q", rec.Code, rec.Body.String())
	}
	if e.sender.count() != 0 || e.status(t, plain) != "dismissed" {
		t.Errorf("mails = %d, status = %s", e.sender.count(), e.status(t, plain))
	}
	var list struct {
		Requests []adminInviteRequest `json:"requests"`
	}
	_ = json.Unmarshal(e.adminDo(t, http.MethodGet, "/admin/invite-requests").Body.Bytes(), &list)
	if len(list.Requests) != 0 {
		t.Errorf("a dismissed request is still listed: %+v", list.Requests)
	}
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+plain+"/dismiss"); rec.Code != http.StatusOK {
		t.Errorf("dismiss again = %d, want 200", rec.Code)
	}
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+plain+"/approve"); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "already_dismissed") {
		t.Errorf("approve after dismiss = %d %q", rec.Code, rec.Body.String())
	}

	failed := e.requestIDFor(t, "failed@example.com")
	e.sender.err = errors.New("down")
	e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+failed+"/approve")
	e.sender.err = nil
	e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+failed+"/dismiss")
	var disabled bool
	if err := e.pool.QueryRow(ctx, `SELECT disabled_at IS NOT NULL FROM invite_codes WHERE note = $1`, db.InviteRequestCodeNote).Scan(&disabled); err != nil || !disabled {
		t.Errorf("the code a failed send left should be disabled (err %v, disabled %v)", err, disabled)
	}
	if e.sender.count() != 0 {
		t.Errorf("dismissing sent mail")
	}

	done := e.requestIDFor(t, "done@example.com")
	e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+done+"/approve")
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+done+"/dismiss"); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "already_approved") {
		t.Errorf("dismiss after approve = %d %q", rec.Code, rec.Body.String())
	}
	if rec := e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+uuid.NewString()+"/approve"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown id = %d, want 404", rec.Code)
	}
}

func TestRequestCodeAdmitsEmailSignupAndIsRefusedForSpotify(t *testing.T) {
	ctx := context.Background()
	e := newIREnv(t, true)
	id := e.requestIDFor(t, "joiner@example.com")
	e.adminDo(t, http.MethodPost, "/admin/invite-requests/"+id+"/approve")
	var code string
	if err := e.pool.QueryRow(ctx, `SELECT code FROM invite_codes WHERE note = $1`, db.InviteRequestCodeNote).Scan(&code); err != nil {
		t.Fatal(err)
	}

	// Refused for a Spotify signup, and not spent by the refusal.
	_, err := db.UpsertUserWithAdmission(ctx, e.pool, db.User{SpotifyUserID: "spotify-" + uuid.NewString(),
		EncryptedRefreshToken: []byte("x"), RefreshTokenNonce: []byte("123456789012")}, code, true, db.NoSpotifyCap)
	if !errors.Is(err, db.ErrInviteNotSpotify) {
		t.Fatalf("spotify signup err = %v, want ErrInviteNotSpotify", err)
	}

	// Admits an email signup.
	th := auth.HashEmailLoginToken("request-token")
	if err := db.InsertEmailLoginToken(ctx, e.pool, db.EmailLoginToken{
		TokenHash: th, CodeHash: db.EmailCodeHash(th, "123456"), Email: "joiner@example.com",
		Purpose: db.EmailPurposeLogin, InviteCode: code, ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConsumeEmailLoginToken(ctx, e.pool, th, true, nil); err != nil {
		t.Fatalf("email signup with the request's code: %v", err)
	}
	var n int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM user_identities WHERE provider = 'email' AND subject = 'joiner@example.com'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("account not created (n=%d, err=%v)", n, err)
	}
}

func TestAdminListReportsFullAtTheCap(t *testing.T) {
	e := newIREnv(t, true)
	ctx := context.Background()
	full := func() bool {
		var got struct {
			Full bool `json:"full"`
		}
		if err := json.Unmarshal(e.adminDo(t, http.MethodGet, "/admin/invite-requests").Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got.Full
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO invite_requests (email) SELECT 'p' || g || '@example.com' FROM generate_series(1, $1) g`, db.MaxPendingInviteRequests-1); err != nil {
		t.Fatal(err)
	}
	if full() {
		t.Error("full = true one below the cap")
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO invite_requests (email) VALUES ('last@example.com')`); err != nil {
		t.Fatal(err)
	}
	if !full() {
		t.Error("full = false at the cap")
	}
}
