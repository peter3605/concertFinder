package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/email"
)

// InviteMailSender is the one method of email.Sender the approval needs;
// tests fake it.
type InviteMailSender interface {
	Send(ctx context.Context, m email.Message) error
}

// inviteSendTimeout bounds the approval mail. The send runs on a context
// detached from the request, so a closed tab cannot stop the bookkeeping.
const inviteSendTimeout = 45 * time.Second

type adminInviteRequest struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	CreatedAt  string `json:"created_at"`
	CodeMinted bool   `json:"code_minted"`
}

// ListInviteRequests answers GET /api/admin/invite-requests: pending only,
// oldest first.
func (h *AdminHandler) ListInviteRequests(w http.ResponseWriter, r *http.Request) {
	rows, err := db.ListPendingInviteRequests(r.Context(), h.Pool)
	if err != nil {
		slog.Error("admin: list invite requests failed", "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	out := make([]adminInviteRequest, 0, len(rows))
	for _, q := range rows {
		out = append(out, adminInviteRequest{
			ID:         q.ID.String(),
			Email:      q.Email,
			CreatedAt:  q.CreatedAt.UTC().Format(time.RFC3339),
			CodeMinted: q.CodeMinted,
		})
	}
	writeJSON(w, map[string]any{"requests": out, "full": len(rows) >= db.MaxPendingInviteRequests})
}

func requestID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		return uuid.Nil, false
	}
	return id, true
}

// ApproveInviteRequest answers POST /api/admin/invite-requests/{id}/approve.
// The steps are db.BeginInviteApproval (lock, mint or reuse, lease), the send,
// and db.FinishInviteApproval. A failed send leaves the request pending with
// its code, so approving again sends the same code and mints nothing.
func (h *AdminHandler) ApproveInviteRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	claim, err := db.BeginInviteApproval(r.Context(), h.Pool, id)
	if err != nil {
		slog.Error("admin: begin invite approval failed", "request", id, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	switch claim.State {
	case db.ApproveNotFound:
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		return
	case db.ApproveDone:
		writeJSON(w, map[string]string{"status": "approved"})
		return
	case db.ApproveDismissed:
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "already_dismissed"})
		return
	case db.ApproveInProgress:
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "in_progress"})
		return
	}

	// Detached: the lease is held, and the row must be left in a state the
	// next approval understands whether or not the browser is still there.
	bg := context.WithoutCancel(r.Context())
	sendCtx, cancel := context.WithTimeout(bg, inviteSendTimeout)
	defer cancel()
	link := strings.TrimRight(h.SiteBaseURL, "/") + "/login?invite=" + url.QueryEscape(claim.Code)
	var sendErr error
	if h.Sender == nil {
		sendErr = errNoInviteSender
	} else {
		sendErr = h.Sender.Send(sendCtx, email.RenderInviteApproved(claim.Email, link, claim.Code))
	}
	finCtx, finCancel := context.WithTimeout(bg, 10*time.Second)
	defer finCancel()
	if sendErr != nil {
		// An SMTP error can quote the recipient, so the address is stripped.
		slog.Error("admin: invite approval send failed", "request", id, "err", redactAddress(sendErr.Error(), claim.Email))
		if err := db.FinishInviteApproval(finCtx, h.Pool, id, claim.Lease, false); err != nil {
			slog.Error("admin: release invite approval lease failed", "request", id, "err", err)
		}
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "send_failed"})
		return
	}
	if err := db.FinishInviteApproval(finCtx, h.Pool, id, claim.Lease, true); err != nil {
		// The mail went. The row still says pending, so the operator sees it
		// and approving again reuses the code (or finds it redeemed).
		slog.Error("admin: mark invite request approved failed", "request", id, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"status": "approved"})
}

// DismissInviteRequest answers POST /api/admin/invite-requests/{id}/dismiss.
// It sends nothing.
func (h *AdminHandler) DismissInviteRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	state, err := db.DismissInviteRequest(r.Context(), h.Pool, id)
	if err != nil {
		slog.Error("admin: dismiss invite request failed", "request", id, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	switch state {
	case db.DismissNotFound:
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	case db.DismissApproved:
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "already_approved"})
	case db.DismissInProgress:
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "in_progress"})
	default:
		writeJSON(w, map[string]string{"status": "dismissed"})
	}
}
