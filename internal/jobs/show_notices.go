package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/email"
	"github.com/peterho/concertfinder/internal/push"
)

// Notices about a saved show that was canceled or postponed (CF-B43;
// docs/specs/show-status.md "Notices", docs/decisions/0002).
//
// Two jobs. The sweep runs every hour on the wall clock and queues one send per
// person and channel that is owed something; the send asks the database the same
// question again and delivers one message covering everything owed, then writes
// the ledger for what landed. The sweep holds no state, so a restart, a failed
// send or a missed hour is made up by the next one, and the ledger plus river's
// uniqueness are what keep it to one message.

// NoticeInserter is the slice of *river.Client the sweep uses; an interface so a
// test can run the send inline.
type NoticeInserter interface {
	Insert(ctx context.Context, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// SweepShowNoticesWorker is the hourly tick.
type SweepShowNoticesWorker struct {
	river.WorkerDefaults[SweepShowNoticesArgs]
	Pool   *pgxpool.Pool
	Client NoticeInserter
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// OnSaleLead is how long before the public on-sale a reminder is owed
	// (ON_SALE_REMINDER_HOURS, CF-B44b). Zero means none are sent.
	OnSaleLead time.Duration
	// Fallback is the current place of a person with no saved location.
	Fallback FallbackLocation
}

func (w *SweepShowNoticesWorker) Work(ctx context.Context, _ *river.Job[SweepShowNoticesArgs]) error {
	now := time.Now()
	if w.Now != nil {
		now = w.Now()
	}
	owed, err := db.ListOwedShowNotices(ctx, w.Pool, now, uuid.Nil, "")
	if err != nil {
		return err
	}
	w.queue(ctx, "show notices", owed, func(u uuid.UUID, ch db.Channel) river.JobArgs {
		return SendShowNoticeArgs{UserID: u, Channel: string(ch)}
	})
	return w.sweepOnSale(ctx, now)
}

// queue inserts one send per person and channel that is owed something.
func (w *SweepShowNoticesWorker) queue(ctx context.Context, what string, owed []db.OwedNotice, args func(uuid.UUID, db.Channel) river.JobArgs) {
	type target struct {
		user    uuid.UUID
		channel db.Channel
	}
	seen := map[target]struct{}{}
	queued := 0
	for _, o := range owed {
		t := target{o.UserID, o.Channel}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		// nil opts: the uniqueness is declared on the args, and opts given here
		// would replace it (the same rule ScanConcertsArgs documents).
		if _, err := w.Client.Insert(ctx, args(o.UserID, o.Channel), nil); err != nil {
			slog.Warn(what+": enqueue failed", "user", o.UserID, "channel", string(o.Channel), "err", err)
			continue
		}
		queued++
	}
	if len(owed) > 0 {
		slog.Info(what+": swept", "owed", len(owed), "sends_queued", queued)
	}
}

// SendShowNoticeWorker delivers one person's owed notices on one channel.
type SendShowNoticeWorker struct {
	river.WorkerDefaults[SendShowNoticeArgs]
	Pool             *pgxpool.Pool
	Sender           MailSender
	UnsubscribeBase  string
	UnsubscribeToken func(userID uuid.UUID) string
	// Push is nil when the deployment has no push configuration; the push side
	// then does nothing, as SendPushWorker does. Assigned only when there is a
	// client: a nil *push.Client stored here would read as non-nil.
	Push noticePusher
	Now  func() time.Time
}

// noticePusher is the slice of *push.Client the notice uses, so the round's
// bookkeeping is testable without an APNs host.
type noticePusher interface {
	pushSender
	Environments() []string
}

func (w *SendShowNoticeWorker) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *SendShowNoticeWorker) Work(ctx context.Context, job *river.Job[SendShowNoticeArgs]) error {
	ch := db.Channel(job.Args.Channel)
	if ch != db.ChannelEmail && ch != db.ChannelPush {
		return nil // nothing sent under a channel this build does not know
	}
	user, err := db.GetUserByID(ctx, w.Pool, job.Args.UserID)
	if err != nil {
		return err
	}
	// Opted out between the sweep and now: the question below checks the
	// switches too, and says nothing is owed.
	owed, err := db.ListOwedShowNotices(ctx, w.Pool, w.now(), user.ID, ch)
	if err != nil {
		return err
	}
	if len(owed) == 0 {
		return nil
	}
	entries, keys, err := noticeEntries(owed)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	if ch == db.ChannelEmail {
		return w.sendEmail(ctx, user, entries, keys)
	}
	return w.sendPush(ctx, user, entries, keys)
}

func (w *SendShowNoticeWorker) sendEmail(ctx context.Context, user db.User, entries []email.NoticeEntry, keys []db.NoticeKey) error {
	unsub := w.UnsubscribeBase + "/api/unsubscribe?token=" + w.UnsubscribeToken(user.ID)
	msg := email.RenderShowNotices(audienceFor(user, w.UnsubscribeBase, unsub), entries)
	return deliverNoticeEmail(ctx, w.Pool, w.Sender, "show notice", user.ID, msg, keys, len(entries))
}

func (w *SendShowNoticeWorker) sendPush(ctx context.Context, user db.User, entries []email.NoticeEntry, keys []db.NoticeKey) error {
	if w.Push == nil {
		return nil
	}
	return deliverNoticePush(ctx, w.Pool, w.Push, "show notice", user.ID, noticeNotification(entries), keys, len(entries))
}

// deliverNoticeEmail sends one email about shows and writes the notice ledger
// for them. The same ordering as every other email: send first, record only
// what landed (sendAndRecord). A failed send leaves it owed, so the retry and
// the next sweep find it again.
func deliverNoticeEmail(ctx context.Context, pool *pgxpool.Pool, sender MailSender, what string, userID uuid.UUID, msg email.Message, keys []db.NoticeKey, shows int) error {
	dedup := make([]string, len(keys))
	for i, k := range keys {
		dedup[i] = k.DedupKey
	}
	if err := sendAndRecord(ctx, sender, msg, dedup, func(ctx context.Context, _ []string) error {
		return db.RecordShowNotices(ctx, pool, userID, db.ChannelEmail, keys)
	}); err != nil {
		slog.Warn(what+": email failed; left owed so the retry re-sends", "err", err, "user", userID)
		return err
	}
	slog.Info(what+" sent", "user", userID, "channel", "email", "shows", shows)
	return nil
}

// deliverNoticePush pushes one notification to the person's devices and writes
// the notice ledger.
func deliverNoticePush(ctx context.Context, pool *pgxpool.Pool, pusher noticePusher, what string, userID uuid.UUID, n push.Notification, keys []db.NoticeKey, shows int) error {
	devices, err := db.ListLiveDevices(ctx, pool, userID)
	if err != nil {
		return err
	}
	devices = forEnvironment(devices, pusher.Environments(), userID)
	if len(devices) == 0 {
		return nil
	}
	sent, retired, transient := sendToDevices(ctx, pusher, n, devices, userID, func(d db.Device) {
		if derr := db.DisableDevice(ctx, pool, userID, d.DeviceToken); derr != nil {
			slog.Warn("push: disable device failed", "err", derr, "user", userID)
		}
	})
	// Recorded after the round, and only when nothing failed in a way a retry
	// could fix: a token that is dead will never succeed, so it counts as
	// handled, exactly as in SendPushWorker.
	if transient == 0 {
		if err := db.RecordShowNotices(ctx, pool, userID, db.ChannelPush, keys); err != nil {
			return err
		}
	}
	slog.Info(what+" pushed", "user", userID, "shows", shows,
		"deliveries", sent, "devices_retired", retired, "transient_failures", transient)
	if transient > 0 {
		return fmt.Errorf("push: %d send(s) failed transiently", transient)
	}
	return nil
}

// noticeEntries turns owed notices into what a message lists: one entry per
// show and kind, grouped as the feed groups them (a festival matched by two
// saved acts is one entry), soonest first, and the ledger keys that sending it
// covers. The status is the owed kind, not whatever the row's own body says.
func noticeEntries(owed []db.OwedNotice) ([]email.NoticeEntry, []db.NoticeKey, error) {
	byKind := map[string][]concerts.Concert{}
	keys := make([]db.NoticeKey, 0, len(owed))
	for _, o := range owed {
		cs, err := concerts.Assemble([][]byte{o.Data})
		if err != nil {
			return nil, nil, err
		}
		c := cs[0]
		c.Status = o.Kind
		byKind[o.Kind] = append(byKind[o.Kind], c)
		keys = append(keys, db.NoticeKey{DedupKey: o.DedupKey, Kind: o.Kind})
	}
	var entries []email.NoticeEntry
	for kind, cs := range byKind {
		for _, ev := range concerts.GroupEvents(cs) {
			entries = append(entries, email.NoticeEntry{Kind: kind, Event: ev})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if !a.Event.Date.Equal(b.Event.Date) {
			return a.Event.Date.Before(b.Event.Date)
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Event.EventKey < b.Event.EventKey
	})
	return entries, keys, nil
}

// noticeNotification renders the push for a set of entries. One show reads
// "Canceled" / "<artist> at <venue>, <Mon, Jan 2>"; several are "Changes to <n>
// shows you saved". The payload uses only fields the shipped app already knows,
// aimed at the first show, so a tap opens what an alert for it opens.
func noticeNotification(entries []email.NoticeEntry) push.Notification {
	first := entries[0].Event
	name := first.Acts[0].Artist.Name
	if len(first.Acts) > 1 {
		name = fmt.Sprintf("%s and %d more", name, len(first.Acts)-1)
	}
	day := first.LocalDayTime().Format("Mon, Jan 2")
	title := concerts.StatusLabel(entries[0].Kind)
	body := fmt.Sprintf("%s at %s, %s", name, first.Venue, day)
	collapse := first.EventKey
	if len(entries) > 1 {
		title = fmt.Sprintf("Changes to %d shows you saved", len(entries))
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Event.Acts[0].Artist.Name)
		}
		body = strings.Join(names, ", ")
		collapse = "show-notices"
	}
	return push.Notification{
		CollapseID: collapse,
		Payload: push.Payload{
			APS: push.APS{
				Alert:    push.Alert{Title: title, Body: body},
				Sound:    "default",
				ThreadID: "show-changes",
			},
			EventKey:  first.EventKey,
			DedupKey:  first.Acts[0].DedupKey,
			Artist:    first.Acts[0].Artist.Name,
			Venue:     first.Venue,
			EventDate: first.LocalDay(),
		},
	}
}
