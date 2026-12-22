package jobs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/email"
	"github.com/peterho/concertfinder/internal/push"
)

// The reminder before tickets go on sale (CF-B44b; docs/specs/on-sale.md
// "Reminders", docs/decisions/0004). The hourly notice sweep asks who is owed
// one and queues a send per person and channel; the send asks again and records
// what landed, after the send, in the notice ledger. Nothing is kept in
// between, so a restart, a failed send or a missed hour is made up by the next
// sweep while the on-sale is still ahead.

// owedOnSale asks db.ListOwedOnSaleReminders with the places that count now.
func owedOnSale(ctx context.Context, pool *pgxpool.Pool, now time.Time, lead time.Duration,
	fallback FallbackLocation, userID uuid.UUID, ch db.Channel) ([]db.OwedNotice, error) {
	current, err := currentLocationKeys(ctx, pool)
	if err != nil {
		return nil, err
	}
	return db.ListOwedOnSaleReminders(ctx, pool, db.OnSaleQuery{
		Now: now, Lead: lead, UserID: userID, Channel: ch, Current: current,
		FallbackKey: LocationKey(concerts.Location{
			Latitude: fallback.Latitude, Longitude: fallback.Longitude, RadiusMiles: fallback.RadiusMiles,
		}),
	})
}

func (w *SweepShowNoticesWorker) sweepOnSale(ctx context.Context, now time.Time) error {
	if w.OnSaleLead <= 0 {
		return nil // off: nothing is asked (CFI-11)
	}
	owed, err := owedOnSale(ctx, w.Pool, now, w.OnSaleLead, w.Fallback, uuid.Nil, "")
	if err != nil {
		return err
	}
	w.queue(ctx, "on-sale reminders", owed, func(u uuid.UUID, ch db.Channel) river.JobArgs {
		return SendOnSaleReminderArgs{UserID: u, Channel: string(ch)}
	})
	return nil
}

// SendOnSaleReminderWorker delivers one person's owed reminders on one channel.
type SendOnSaleReminderWorker struct {
	river.WorkerDefaults[SendOnSaleReminderArgs]
	Pool             *pgxpool.Pool
	Sender           MailSender
	UnsubscribeBase  string
	UnsubscribeToken func(userID uuid.UUID) string
	// Push is nil when the deployment has no push configuration (see
	// SendShowNoticeWorker.Push).
	Push     noticePusher
	Now      func() time.Time
	Lead     time.Duration
	Fallback FallbackLocation
}

func (w *SendOnSaleReminderWorker) Work(ctx context.Context, job *river.Job[SendOnSaleReminderArgs]) error {
	ch := db.Channel(job.Args.Channel)
	// A job queued before the setting was removed sends nothing.
	if w.Lead <= 0 || (ch != db.ChannelEmail && ch != db.ChannelPush) {
		return nil
	}
	if ch == db.ChannelPush && w.Push == nil {
		return nil
	}
	user, err := db.GetUserByID(ctx, w.Pool, job.Args.UserID)
	if err != nil {
		return err
	}
	return db.WithSendLock(ctx, w.Pool, user.ID, ch, func(ctx context.Context) error {
		return w.send(ctx, user, ch)
	})
}

func (w *SendOnSaleReminderWorker) send(ctx context.Context, user db.User, ch db.Channel) error {
	now := time.Now()
	if w.Now != nil {
		now = w.Now()
	}
	owed, err := owedOnSale(ctx, w.Pool, now, w.Lead, w.Fallback, user.ID, ch)
	if err != nil {
		return err
	}
	if len(owed) == 0 {
		return nil
	}
	// The query gives them soonest on-sale first, and grouping keeps the order
	// in which each night first appears.
	cs := make([]concerts.Concert, 0, len(owed))
	keys := make([]db.NoticeKey, 0, len(owed))
	for _, o := range owed {
		one, err := concerts.Assemble([][]byte{o.Data})
		if err != nil {
			return err
		}
		cs = append(cs, one...)
		keys = append(keys, db.NoticeKey{DedupKey: o.DedupKey, Kind: o.Kind})
	}
	events := concerts.GroupEvents(cs)
	if len(events) == 0 {
		return nil
	}
	if ch == db.ChannelPush {
		return deliverNoticePush(ctx, w.Pool, w.Push, "on-sale reminder", user.ID, onSaleNotification(events), keys, len(events))
	}
	unsub := w.UnsubscribeBase + "/api/unsubscribe?token=" + w.UnsubscribeToken(user.ID)
	msg := email.RenderOnSaleReminder(audienceFor(user, w.UnsubscribeBase, unsub), events)
	return deliverNoticeEmail(ctx, w.Pool, w.Sender, "on-sale reminder", user.ID, msg, keys, len(events))
}

// onSaleNotification renders the push. The payload uses the fields a status
// notice does, aimed at the first show, so a tap opens it.
func onSaleNotification(events []concerts.Event) push.Notification {
	first := events[0]
	name := first.Acts[0].Artist.Name
	if len(first.Acts) > 1 {
		name = fmt.Sprintf("%s and %d more", name, len(first.Acts)-1)
	}
	title := "On sale soon"
	body := fmt.Sprintf("%s at %s: %s", name, first.Venue, email.OnSaleTime(first))
	collapse := first.EventKey
	if len(events) > 1 {
		title = fmt.Sprintf("%d shows go on sale soon", len(events))
		names := make([]string, 0, len(events))
		for _, e := range events {
			names = append(names, e.Acts[0].Artist.Name)
		}
		body = strings.Join(names, ", ")
		collapse = "on-sale"
	}
	return push.Notification{
		CollapseID: collapse,
		Payload: push.Payload{
			APS: push.APS{
				Alert:    push.Alert{Title: title, Body: body},
				Sound:    "default",
				ThreadID: "on-sale",
			},
			EventKey:  first.EventKey,
			DedupKey:  first.Acts[0].DedupKey,
			Artist:    first.Acts[0].Artist.Name,
			Venue:     first.Venue,
			EventDate: first.LocalDay(),
		},
	}
}
