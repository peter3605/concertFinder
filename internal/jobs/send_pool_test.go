package jobs

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/email"
)

// db.WithSendLock takes two pooled connections per send (CF-B44b).

const sendsAtOnceDeadline = 20 * time.Second

// sendsAtOnce is the context for sends that run at the same time, so that a
// starved pool fails in seconds. Call the returned check once they are done.
func (e *noticeEnv) sendsAtOnce() (context.Context, func()) {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(e.ctx, sendsAtOnceDeadline)
	e.t.Cleanup(cancel)
	return ctx, func() {
		e.t.Helper()
		if ctx.Err() != nil {
			s := e.pool.Stat()
			e.t.Fatalf("sends did not finish in %s with a pool of %d: db.WithSendLock needs two connections per concurrent send",
				sendsAtOnceDeadline, s.MaxConns())
		}
	}
}

// gatheringMail holds every send until want of them are in flight, so that
// all of them hold their send lock's connection at the same moment.
type gatheringMail struct {
	capturingMail
	want    int
	mu      sync.Mutex
	waiting int
	all     chan struct{}
}

func (g *gatheringMail) Send(ctx context.Context, m email.Message) error {
	g.mu.Lock()
	g.waiting++
	if g.waiting == g.want {
		close(g.all)
	}
	g.mu.Unlock()
	select {
	case <-g.all:
		return g.capturingMail.Send(ctx, m)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Production's margin: every River worker sending at once, each to a different
// person, on the default pool.
func TestEveryWorkerSendingAtOnceFitsTheDefaultPool(t *testing.T) {
	if db.DefaultMaxConns < 2*MaxWorkers {
		t.Fatalf("db.DefaultMaxConns = %d, below twice MaxWorkers (%d)", db.DefaultMaxConns, MaxWorkers)
	}
	e := newNoticeEnv(t)
	if got := e.pool.Config().MaxConns; got != db.DefaultMaxConns {
		t.Fatalf("test pool holds %d, want db.DefaultMaxConns", got)
	}
	c := e.futureShow("Busy Act", "2027-03-04", "")
	mail := &gatheringMail{want: MaxWorkers, all: make(chan struct{})}
	w := &SendInstantNotifyWorker{Pool: e.pool, Sender: mail, UnsubscribeBase: "https://example.test",
		UnsubscribeToken: func(uuid.UUID) string { return "tok" }}
	var users []uuid.UUID
	for range MaxWorkers {
		users = append(users, e.cityUser(false))
	}

	ctx, inTime := e.sendsAtOnce()
	var wg sync.WaitGroup
	errs := make([]error, len(users))
	for i, u := range users {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = w.Work(ctx, &river.Job[SendInstantNotifyArgs]{JobRow: &rivertype.JobRow{},
				Args: SendInstantNotifyArgs{UserID: u, DedupKeys: []string{c.DedupKey}}})
		}()
	}
	wg.Wait()
	inTime()
	for _, err := range errs {
		if err != nil {
			t.Errorf("send: %v", err)
		}
	}
	if len(mail.msgs) != MaxWorkers {
		t.Errorf("%d emails, want %d", len(mail.msgs), MaxWorkers)
	}
}
