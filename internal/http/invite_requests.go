package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/db"
)

// InviteRequestHandler serves POST /api/invite-requests (CF-B38,
// docs/specs/invite-requests.md): a stranger asks for an invite.
//
// Nothing here admits anyone, and nothing here says anything about who has an
// account (CFI-5): the answer is 202 for every well-formed address, and the
// lookup and the write happen after it is written, as email sign-in does, so
// neither status nor timing depends on the address. It sends no mail and never
// logs the address (CFI-6, CFI-7).
type InviteRequestHandler struct {
	Pool *pgxpool.Pool
	// InviteRequired is config.InviteRequired. With the gate off nobody needs
	// to ask, and nothing is written.
	InviteRequired bool
	// Background runs the lookup and write after the 202 is written. Nil runs
	// it on a goroutine; tests hold or run it inline.
	Background func(func())
}

// NewInviteRequestLimiter is the per-IP bucket on the endpoint: a burst of 5,
// refilling one a minute. Built once, in main.go, and passed to Mount.
func NewInviteRequestLimiter() *auth.IPRateLimit { return auth.NewIPRateLimit(1.0/60, 5) }

// Mount registers the route. It belongs outside /api/auth and /api/me.
func (h *InviteRequestHandler) Mount(r chi.Router, limit *auth.IPRateLimit) {
	r.With(limit.Middleware).Post("/invite-requests", h.Post)
}

type inviteRequestBody struct {
	Email string `json:"email"`
}

// Post answers POST /api/invite-requests.
func (h *InviteRequestHandler) Post(w http.ResponseWriter, r *http.Request) {
	var req inviteRequestBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	// The same normalizer email sign-in uses. Refusing a malformed address
	// says nothing about accounts.
	addr, ok := auth.NormalizeEmail(req.Email)
	if !ok {
		http.Error(w, "enter a valid email address", http.StatusBadRequest)
		return
	}
	writeJSONStatus(w, http.StatusAccepted, map[string]string{"status": "received"})

	run := h.Background
	if run == nil {
		run = func(f func()) { go f() }
	}
	run(func() {
		// Detached from the request, which is already answered.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		h.record(ctx, addr)
	})
}

// record decides whether to write and writes. Nothing here may change the
// response, which has gone. No branch logs the address.
func (h *InviteRequestHandler) record(ctx context.Context, addr string) {
	if !h.InviteRequired {
		return
	}
	known, err := db.EmailIdentityExists(ctx, h.Pool, addr)
	if err != nil {
		slog.Error("invite request: identity lookup failed", "err", redactAddress(err.Error(), addr))
		return
	}
	if known {
		return
	}
	if _, err := db.CreateInviteRequest(ctx, h.Pool, addr); err != nil {
		if errors.Is(err, db.ErrInviteRequestsFull) {
			slog.Warn("invite request: too many pending; request dropped",
				"cap", db.MaxPendingInviteRequests, "remedy", "approve or dismiss requests on /admin")
			return
		}
		slog.Error("invite request: write failed", "err", redactAddress(err.Error(), addr))
	}
}

// redactAddress replaces every occurrence of addr in s, ignoring case, with
// "[address]". An SMTP error can quote the recipient, and a log line must not
// (CFI-6).
func redactAddress(s, addr string) string {
	if addr == "" {
		return s
	}
	return regexp.MustCompile(`(?i)`+regexp.QuoteMeta(addr)).ReplaceAllString(s, "[address]")
}
