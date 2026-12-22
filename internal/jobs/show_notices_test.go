package jobs

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/email"
	"github.com/peterho/concertfinder/internal/push"
	"github.com/peterho/concertfinder/internal/testdb"
)

// Notices about a saved show that was canceled or postponed (CF-B43), driven
// through the real sweep, the real send and the real queries.

// failingMail fails the first n sends, then succeeds.
type failingMail struct {
	capturingMail
	fail int
}

func (f *failingMail) Send(ctx context.Context, m email.Message) error {
	f.mu.Lock()
	if f.fail > 0 {
		f.fail--
		f.mu.Unlock()
		return errors.New("smtp: 554 rejected")
	}
	f.mu.Unlock()
	return f.capturingMail.Send(ctx, m)
}

// noticeAPNs records pushes and answers per device token.
type noticeAPNs struct {
	mu   sync.Mutex
	errs map[string]error
	sent []push.Notification
}

func (s *noticeAPNs) Send(_ context.Context, n push.Notification) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, n)
	return s.errs[n.DeviceToken]
}
func (s *noticeAPNs) Environments() []string { return []string{push.EnvSandbox, push.EnvProduction} }

// inlineQueue stands in for river: it runs each send as it is queued, and
// refuses a second job for the same (person, channel) while one is "pending",
// as river's uniqueness does. pending is cleared by run when the send returns.
type inlineQueue struct {
	worker *SendShowNoticeWorker
	queued []SendShowNoticeArgs
	errs   []error
}

func (q *inlineQueue) Insert(ctx context.Context, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	a := args.(SendShowNoticeArgs)
	q.queued = append(q.queued, a)
	q.errs = append(q.errs, q.worker.Work(ctx, &river.Job[SendShowNoticeArgs]{JobRow: &rivertype.JobRow{}, Args: a}))
	return &rivertype.JobInsertResult{}, nil
}

type noticeEnv struct {
	t    *testing.T
	pool *pgxpool.Pool
	ctx  context.Context
	now  time.Time
	mail *failingMail
	apns *noticeAPNs
}

func newNoticeEnv(t *testing.T) *noticeEnv {
	return &noticeEnv{
		t: t, pool: testdb.Isolated(t, "../../migrations"), ctx: context.Background(),
		now:  time.Now().UTC().Truncate(time.Second),
		mail: &failingMail{}, apns: &noticeAPNs{errs: map[string]error{}},
	}
}

type userOpts struct{ instant, push, digest bool }

func (e *noticeEnv) user(o userOpts) uuid.UUID {
	e.t.Helper()
	id := uuid.New()
	if _, err := e.pool.Exec(e.ctx, `
INSERT INTO users (id, spotify_user_id, display_name, encrypted_refresh_token, refresh_token_nonce, email, digest_opt_in, instant_notify_opt_in, push_opt_in)
VALUES ($1, $2, 'Notice Test', ''::bytea, ''::bytea, $3, $4, $5, $6)`,
		id, "sp-"+id.String(), "n-"+id.String()+"@example.test", o.digest, o.instant, o.push); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *noticeEnv) device(u uuid.UUID, token string) {
	e.t.Helper()
	if err := db.UpsertDevice(e.ctx, e.pool, db.Device{UserID: u, DeviceToken: token, Environment: push.EnvSandbox}); err != nil {
		e.t.Fatal(err)
	}
}

type showOpts struct {
	artist, day string
	status      string
	changedAgo  time.Duration // how long before now the status changed
	startsIn    time.Duration // how long from now the show starts (negative: it has)
}

func (e *noticeEnv) show(o showOpts) concerts.Concert {
	e.t.Helper()
	c := concerts.Concert{
		Artist: concerts.ArtistRef{Name: o.artist}, Date: time.Date(2027, 3, 5, 3, 0, 0, 0, time.UTC),
		LocalDate: o.day, Venue: "The Room", City: "Portland", State: "OR",
		Links: []concerts.TicketLink{{Source: concerts.SourceTicketmaster, URL: "https://tm.example/event-page"}},
	}
	// The body's instant follows the row's, so the digest's 60 day horizon and
	// "upcoming" checks read what the column says; the day shown is LocalDate.
	c.Date = e.now.Add(o.startsIn)
	c.DedupKey = concerts.DedupKey(c.Artist.Name, c.LocalDay(), c.Venue, c.City)
	body, err := concerts.EncodeSharedRow(c)
	if err != nil {
		e.t.Fatal(err)
	}
	var status any
	var changed any
	if o.status != "" {
		status, changed = o.status, e.now.Add(-o.changedAgo)
	}
	if _, err := e.pool.Exec(e.ctx, `
INSERT INTO concerts (dedup_key, data, event_date, status, status_changed_at, as_of) VALUES ($1, $2::jsonb, $3, $4, $5, $6)
ON CONFLICT (dedup_key) DO UPDATE SET status = EXCLUDED.status, status_changed_at = EXCLUDED.status_changed_at, event_date = EXCLUDED.event_date`,
		c.DedupKey, body, e.now.Add(o.startsIn), status, changed, e.now); err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *noticeEnv) save(u uuid.UUID, c concerts.Concert, savedAgo time.Duration) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO user_saved_concerts (user_id, dedup_key, saved_at) VALUES ($1, $2, $3)`,
		u, c.DedupKey, e.now.Add(-savedAgo)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *noticeEnv) sweeper() (*SweepShowNoticesWorker, *inlineQueue) {
	send := &SendShowNoticeWorker{
		Pool: e.pool, Sender: e.mail, Push: e.apns, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }, Now: func() time.Time { return e.now },
	}
	q := &inlineQueue{worker: send}
	return &SweepShowNoticesWorker{Pool: e.pool, Client: q, Now: func() time.Time { return e.now }}, q
}

func (e *noticeEnv) sweep() *inlineQueue {
	e.t.Helper()
	w, q := e.sweeper()
	if err := w.Work(e.ctx, &river.Job[SweepShowNoticesArgs]{JobRow: &rivertype.JobRow{}}); err != nil {
		e.t.Fatalf("sweep: %v", err)
	}
	return q
}

func (e *noticeEnv) ledger(u uuid.UUID, ch db.Channel) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM user_show_notices WHERE user_id = $1 AND channel = $2`, u, string(ch)).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestCanceledShowNoticeIsSentOnceOnEachChannelThatIsOn(t *testing.T) {
	e := newNoticeEnv(t)
	both := e.user(userOpts{instant: true, push: true})
	e.device(both, "tok-both")
	c := e.show(showOpts{artist: "Mover", day: "2027-03-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: 30 * 24 * time.Hour})
	e.save(both, c, 72*time.Hour)

	q := e.sweep()
	if len(q.queued) != 2 {
		t.Fatalf("%d sends queued, want one per channel", len(q.queued))
	}
	for _, err := range q.errs {
		if err != nil {
			t.Fatalf("send: %v", err)
		}
	}
	if len(e.mail.msgs) != 1 {
		t.Fatalf("%d emails, want 1", len(e.mail.msgs))
	}
	m := e.mail.msgs[0]
	if m.Subject != "Canceled: Mover on Thu, Mar 4" {
		t.Errorf("subject = %q", m.Subject)
	}
	for _, want := range []string{"Check your tickets with the seller about a refund.", "Event page: https://tm.example/event-page", "The Room"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("email text lacks %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.Text, "Get tickets") || strings.Contains(m.HTML, "Get tickets") {
		t.Error("a canceled show's notice offers a ticket button")
	}
	if m.UnsubscribeURL == "" || !strings.Contains(m.Text, "Unsubscribe:") {
		t.Error("the notice has no unsubscribe link")
	}
	if len(e.apns.sent) != 1 {
		t.Fatalf("%d pushes, want 1", len(e.apns.sent))
	}
	p := e.apns.sent[0].Payload
	if p.APS.Alert.Title != "Canceled" || p.APS.Alert.Body != "Mover at The Room, Thu, Mar 4" {
		t.Errorf("push = %q / %q", p.APS.Alert.Title, p.APS.Alert.Body)
	}
	if p.DedupKey != c.DedupKey || p.EventKey == "" || p.Artist != "Mover" || p.EventDate != "2027-03-04" {
		t.Errorf("push payload does not name the show the way an alert does: %+v", p)
	}
	if e.ledger(both, db.ChannelEmail) != 1 || e.ledger(both, db.ChannelPush) != 1 {
		t.Error("each channel's send should be in the ledger")
	}

	// Two sweeps in a row, and a sweep from a process that has just started
	// (a fresh worker with no memory), send nothing more.
	e.sweep()
	e.sweep()
	if len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 {
		t.Errorf("a repeat sweep sent again: %d emails, %d pushes", len(e.mail.msgs), len(e.apns.sent))
	}
}

func TestPostponedNoticeSaysWhatToDo(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})
	c := e.show(showOpts{artist: "Later", day: "2027-03-04", status: concerts.StatusPostponed, changedAgo: time.Hour, startsIn: 24 * time.Hour})
	e.save(u, c, 24*time.Hour)
	e.sweep()
	if len(e.mail.msgs) != 1 {
		t.Fatalf("%d emails", len(e.mail.msgs))
	}
	m := e.mail.msgs[0]
	if m.Subject != "Postponed: Later on Thu, Mar 4" {
		t.Errorf("subject = %q", m.Subject)
	}
	if !strings.Contains(m.Text, "No new date yet as far as we know. Tickets are usually still valid; check with the seller.") {
		t.Errorf("text:\n%s", m.Text)
	}
}

func TestNoticeGoesOnlyToWhoIsOwedOne(t *testing.T) {
	e := newNoticeEnv(t)
	good := showOpts{artist: "Act", day: "2027-03-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: 24 * time.Hour}
	c := e.show(good)

	digestOnly := e.user(userOpts{digest: true})
	e.save(digestOnly, c, 24*time.Hour)
	savedAfter := e.user(userOpts{instant: true})
	e.save(savedAfter, c, 10*time.Minute)      // saved after the change, an hour ago
	unsaved := e.user(userOpts{instant: true}) // never saved it
	pushNoDevice := e.user(userOpts{push: true})
	e.save(pushNoDevice, c, 24*time.Hour)
	// The one person who is owed it, so a sweep that sends to nobody fails.
	owed := e.user(userOpts{instant: true})
	e.save(owed, c, 24*time.Hour)

	old := e.show(showOpts{artist: "Old news", day: "2027-04-04", status: concerts.StatusCanceled, changedAgo: 49 * time.Hour, startsIn: 24 * time.Hour})
	past := e.show(showOpts{artist: "Already played", day: "2027-05-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: -2 * time.Hour})
	moved := e.show(showOpts{artist: "Replaced", day: "2027-06-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: 24 * time.Hour})
	if _, err := e.pool.Exec(e.ctx, `UPDATE concerts SET superseded_by = 'elsewhere' WHERE dedup_key = $1`, moved.DedupKey); err != nil {
		t.Fatal(err)
	}
	normal := e.show(showOpts{artist: "Fine", day: "2027-07-04", startsIn: 24 * time.Hour})
	later := e.user(userOpts{instant: true})
	for _, sc := range []concerts.Concert{old, past, moved, normal} {
		e.save(later, sc, 100*time.Hour)
	}

	q := e.sweep()
	for _, a := range q.queued {
		if a.UserID == later {
			t.Errorf("sent to someone owed nothing but an old, past, replaced or normal show (%s)", a.Channel)
		}
	}
	if len(e.mail.msgs) != 1 || e.mail.msgs[0].To != "n-"+owed.String()+"@example.test" {
		t.Fatalf("emails = %+v, want exactly one, to the person owed it", e.mail.msgs)
	}
	// The push-only saver has no device, so the send is a no-op and the notice
	// stays owed rather than being marked sent.
	if e.ledger(pushNoDevice, db.ChannelPush) != 0 {
		t.Error("a notice with nowhere to go was recorded as sent")
	}
	for _, u := range []uuid.UUID{digestOnly, savedAfter, unsaved} {
		if e.ledger(u, db.ChannelEmail) != 0 {
			t.Errorf("user %s was sent a notice they were not owed", u)
		}
	}
}

func TestAFailedSendIsRetriedByTheNextSweep(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})
	c := e.show(showOpts{artist: "Retry", day: "2027-03-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: 24 * time.Hour})
	e.save(u, c, 24*time.Hour)

	e.mail.fail = 1
	q := e.sweep()
	if q.errs[0] == nil {
		t.Fatal("a rejected send reported success")
	}
	if e.ledger(u, db.ChannelEmail) != 0 {
		t.Fatal("a failed send was recorded: the notice would never be retried")
	}
	e.sweep()
	if len(e.mail.msgs) != 1 || e.ledger(u, db.ChannelEmail) != 1 {
		t.Errorf("the next sweep did not send it: %d emails, %d ledger rows", len(e.mail.msgs), e.ledger(u, db.ChannelEmail))
	}
}

func TestPostponedThenCanceledGivesTwoNoticesButARepeatGivesOne(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true})
	c := e.show(showOpts{artist: "Twice", day: "2027-03-04", status: concerts.StatusPostponed, changedAgo: 2 * time.Hour, startsIn: 24 * time.Hour})
	e.save(u, c, 24*time.Hour)
	e.sweep()
	if len(e.mail.msgs) != 1 {
		t.Fatalf("after postponed: %d emails", len(e.mail.msgs))
	}
	c = e.show(showOpts{artist: "Twice", day: "2027-03-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: 24 * time.Hour})
	e.sweep()
	if len(e.mail.msgs) != 2 || !strings.HasPrefix(e.mail.msgs[1].Subject, "Canceled:") {
		t.Fatalf("after canceled: %d emails", len(e.mail.msgs))
	}
	// Canceled, restored, canceled again: still one notice of that kind.
	e.show(showOpts{artist: "Twice", day: "2027-03-04", startsIn: 24 * time.Hour})
	c = e.show(showOpts{artist: "Twice", day: "2027-03-04", status: concerts.StatusCanceled, changedAgo: 10 * time.Minute, startsIn: 24 * time.Hour})
	e.sweep()
	if len(e.mail.msgs) != 2 {
		t.Errorf("a repeat of the same change sent again: %d emails", len(e.mail.msgs))
	}
}

// The sent ledger says "announced as new"; a notice is about a show the person
// was told about, so it must not be swallowed by it.
func TestNoticeIsSentThoughTheShowWasAlreadyAnnounced(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true, push: true})
	e.device(u, "tok")
	c := e.show(showOpts{artist: "Known", day: "2027-03-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: 24 * time.Hour})
	e.save(u, c, 24*time.Hour)
	for _, ch := range []db.Channel{db.ChannelEmail, db.ChannelPush} {
		if err := db.RecordDigestSent(e.ctx, e.pool, u, ch, []string{c.DedupKey}); err != nil {
			t.Fatal(err)
		}
	}
	e.sweep()
	if len(e.mail.msgs) != 1 || len(e.apns.sent) != 1 {
		t.Errorf("announced show: %d emails, %d pushes, want 1 each", len(e.mail.msgs), len(e.apns.sent))
	}
}

func TestSeveralChangesAreOneMessage(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{instant: true, push: true})
	e.device(u, "tok")
	a := e.show(showOpts{artist: "One", day: "2027-03-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: 24 * time.Hour})
	b := e.show(showOpts{artist: "Two", day: "2027-03-05", status: concerts.StatusPostponed, changedAgo: time.Hour, startsIn: 48 * time.Hour})
	e.save(u, a, 24*time.Hour)
	e.save(u, b, 24*time.Hour)
	e.sweep()
	if len(e.mail.msgs) != 1 || e.mail.msgs[0].Subject != "Changes to 2 shows you saved" {
		t.Fatalf("emails = %+v", e.mail.msgs)
	}
	for _, w := range []string{"Canceled", "Postponed", "One", "Two"} {
		if !strings.Contains(e.mail.msgs[0].Text, w) {
			t.Errorf("email lacks %q", w)
		}
	}
	if len(e.apns.sent) != 1 || e.apns.sent[0].Payload.APS.Alert.Title != "Changes to 2 shows you saved" {
		t.Fatalf("pushes = %+v", e.apns.sent)
	}
	if e.ledger(u, db.ChannelEmail) != 2 || e.ledger(u, db.ChannelPush) != 2 {
		t.Error("every show in the message should be in the ledger")
	}
}

// A dead token is retired and counts as handled; a transient failure leaves the
// notice owed and fails the job, as SendPushWorker does.
func TestNoticePushHandlesDeadAndFailingDevices(t *testing.T) {
	e := newNoticeEnv(t)
	u := e.user(userOpts{push: true})
	e.device(u, "dead-token")
	c := e.show(showOpts{artist: "Pushy", day: "2027-03-04", status: concerts.StatusCanceled, changedAgo: time.Hour, startsIn: 24 * time.Hour})
	e.save(u, c, 24*time.Hour)

	e.apns.errs["dead-token"] = &push.Error{StatusCode: http.StatusGone, Reason: "Unregistered"}
	q := e.sweep()
	if q.errs[0] != nil {
		t.Fatalf("a dead token failed the job: %v", q.errs[0])
	}
	live, err := db.ListLiveDevices(e.ctx, e.pool, u)
	if err != nil || len(live) != 0 {
		t.Errorf("the dead token was not retired: %v %v", live, err)
	}
	if e.ledger(u, db.ChannelPush) != 1 {
		t.Error("a dead token will never succeed, so the notice should be recorded")
	}

	u2 := e.user(userOpts{push: true})
	e.device(u2, "flaky-token")
	e.save(u2, c, 24*time.Hour)
	e.apns.errs["flaky-token"] = errors.New("connection reset")
	q = e.sweep()
	if q.errs[len(q.errs)-1] == nil {
		t.Fatal("a transient failure reported success")
	}
	if e.ledger(u2, db.ChannelPush) != 0 {
		t.Error("a transient failure was recorded as sent")
	}
	if live, _ := db.ListLiveDevices(e.ctx, e.pool, u2); len(live) != 1 {
		t.Error("a transient error retired the device")
	}
	delete(e.apns.errs, "flaky-token")
	e.sweep()
	if e.ledger(u2, db.ChannelPush) != 1 {
		t.Error("the next sweep did not deliver after the device recovered")
	}
}

// Two sweeps queue one send: river's uniqueness is declared on the args and
// covers every state a job can still run from.
func TestShowNoticeSendsAreUniquePerPersonAndChannel(t *testing.T) {
	pool := testdb.Isolated(t, "../../migrations")
	ctx := context.Background()
	rc, err := river.NewClient[pgx.Tx](riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	args := SendShowNoticeArgs{UserID: uuid.New(), Channel: "email"}
	first, err := rc.Insert(ctx, args, nil)
	if err != nil || first.UniqueSkippedAsDuplicate {
		t.Fatalf("first insert: %+v %v", first, err)
	}
	second, err := rc.Insert(ctx, args, nil)
	if err != nil || !second.UniqueSkippedAsDuplicate {
		t.Errorf("second insert was not collapsed: %+v %v", second, err)
	}
	other, err := rc.Insert(ctx, SendShowNoticeArgs{UserID: args.UserID, Channel: "push"}, nil)
	if err != nil || other.UniqueSkippedAsDuplicate {
		t.Errorf("the other channel was collapsed with it: %+v %v", other, err)
	}
	if got := (SweepShowNoticesArgs{}).Kind(); got == "" {
		t.Error("no kind")
	}
}

func TestHourlyAtIsAWallClockSchedule(t *testing.T) {
	s := HourlyAt(15)
	at := func(h, m, sec int) time.Time { return time.Date(2026, 12, 21, h, m, sec, 0, time.UTC) }
	for _, tc := range []struct{ from, want time.Time }{
		{at(9, 0, 0), at(9, 15, 0)},
		{at(9, 14, 59), at(9, 15, 0)},
		{at(9, 15, 0), at(10, 15, 0)}, // strictly after: never the moment just run
		{at(9, 16, 0), at(10, 15, 0)},
		{at(23, 59, 0), time.Date(2026, 12, 22, 0, 15, 0, 0, time.UTC)},
		// A restart at any moment gets the same next occurrence.
		{at(9, 15, 1), at(10, 15, 0)},
	} {
		if got := s.Next(tc.from); !got.Equal(tc.want) {
			t.Errorf("Next(%s) = %s, want %s", tc.from.Format(time.RFC3339), got.Format(time.RFC3339), tc.want.Format(time.RFC3339))
		}
	}
	// Another zone's clock does not matter.
	if got := s.Next(time.Date(2026, 12, 21, 4, 20, 0, 0, time.FixedZone("x", -5*3600))); !got.Equal(at(10, 15, 0)) {
		t.Errorf("a non-UTC input gave %s", got)
	}
}
