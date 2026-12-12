// Package httpapi is the Business API surface described in
// docs/13_API_Requirements.md. This file covers the Draft-state endpoints:
//
//	POST   /applications
//	GET    /applications
//	GET    /applications/{id}
//	PATCH  /applications/{id}
//	GET    /applications/{id}/owners
//	POST   /applications/{id}/owners        (FR-017: grant co-owner/contributor)
//	DELETE /applications/{id}/owners/{userId} (FR-017: revoke)
//	POST   /applications/{id}/ownership-transfer   (FR-016: nominate a new primary owner)
//	GET    /applications/{id}/ownership-transfer   (FR-016: the current pending transfer, if any)
//	POST   /ownership-transfers/{transferId}/accept (FR-016: nominee accepts)
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

type ApplicationHandler struct {
	svc *service.ApplicationService
	// holdOf is an administrator's suspension of the application
	// (domain.ErrNotFound if none), shown on GET /applications/{id}.
	holdOf func(ctx context.Context, applicationID string) (domain.AdminHold, error)
}

// SetHolds lets GET /applications/{id} say whether an administrator
// suspended the application, by whom and why.
func (h *ApplicationHandler) SetHolds(holdOf func(ctx context.Context, applicationID string) (domain.AdminHold, error)) {
	h.holdOf = holdOf
}

func NewApplicationHandler(svc *service.ApplicationService) *ApplicationHandler {
	return &ApplicationHandler{svc: svc}
}

type registerApplicationRequest struct {
	Name                string `json:"name"`
	Description         string `json:"description"`
	OwningDepartmentID  string `json:"owning_department_id"`
	DeploymentYAMLDraft string `json:"deployment_yaml_draft"`
}

type applicationResponse struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Description         string  `json:"description"`
	OwningDepartmentID  string  `json:"owning_department_id"`
	CreatedBy           string  `json:"created_by"`
	LifecycleStatus     string  `json:"lifecycle_status"`
	DeploymentYAMLDraft string  `json:"deployment_yaml_draft,omitempty"`
	CreatedAt           string  `json:"created_at"`
	UpdatedAt           string  `json:"updated_at"`
	ValidatedAt         *string `json:"validated_at,omitempty"`
	// Hold is an administrator's suspension (DEC-030), on GET
	// /applications/{id} only; null when there is none.
	Hold *adminHoldResponse `json:"hold,omitempty"`
}

func toApplicationResponse(a domain.Application) applicationResponse {
	resp := applicationResponse{
		ID:                  a.ID,
		Name:                a.Name,
		Description:         a.Description,
		OwningDepartmentID:  a.OwningDepartmentID,
		CreatedBy:           a.CreatedBy,
		LifecycleStatus:     string(a.LifecycleStatus),
		DeploymentYAMLDraft: a.DeploymentYAMLDraft,
		CreatedAt:           a.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:           a.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
	if a.ValidatedAt != nil {
		formatted := a.ValidatedAt.Format("2006-01-02T15:04:05Z07:00")
		resp.ValidatedAt = &formatted
	}
	return resp
}

// Register handles POST /applications — FR-011.
func (h *ApplicationHandler) Register(w http.ResponseWriter, r *http.Request) {
	caller, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing authenticated caller")
		return
	}

	var req registerApplicationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON")
		return
	}
	if req.Name == "" || req.OwningDepartmentID == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "name and owning_department_id are required")
		return
	}

	app, err := h.svc.Register(r.Context(), service.RegisterApplicationInput{
		Name:                req.Name,
		Description:         req.Description,
		OwningDepartmentID:  req.OwningDepartmentID,
		DeploymentYAMLDraft: req.DeploymentYAMLDraft,
		RegisteredBy:        caller,
	})
	if err != nil {
		writeApplicationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toApplicationResponse(app))
}

// List handles GET /applications.
func (h *ApplicationHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	apps, err := h.svc.List(r.Context(), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to list applications")
		return
	}
	out := make([]applicationResponse, 0, len(apps))
	for _, a := range apps {
		out = append(out, toApplicationResponse(a))
	}
	writeJSON(w, http.StatusOK, map[string]any{"applications": out})
}

// Get handles GET /applications/{id}.
func (h *ApplicationHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	app, err := h.svc.Get(r.Context(), id)
	if err != nil {
		writeApplicationError(w, err)
		return
	}
	resp := toApplicationResponse(app)
	if h.holdOf != nil {
		hold, err := h.holdOf(r.Context(), id)
		switch {
		case err == nil:
			resp.Hold = toAdminHoldResponse(&hold)
		case !errors.Is(err, domain.ErrNotFound):
			writeApplicationError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

type updateMetadataRequest struct {
	Description string `json:"description"`
}

// UpdateMetadata handles PATCH /applications/{id} — FR-013.
func (h *ApplicationHandler) UpdateMetadata(w http.ResponseWriter, r *http.Request) {
	caller, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing authenticated caller")
		return
	}
	id := chi.URLParam(r, "id")

	var req updateMetadataRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON")
		return
	}

	app, err := h.svc.UpdateMetadata(r.Context(), id, caller.ID, req.Description)
	if err != nil {
		writeApplicationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toApplicationResponse(app))
}

type ownerResponse struct {
	UserID        string `json:"user_id"`
	OwnershipRole string `json:"ownership_role"`
	Status        string `json:"status"`
	AssignedAt    string `json:"assigned_at"`
}

// ListOwners handles GET /applications/{id}/owners — supports FR-015's
// acceptance criterion that ownership is queryable at all times.
func (h *ApplicationHandler) ListOwners(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	owners, err := h.svc.ListOwners(r.Context(), id)
	if err != nil {
		writeApplicationError(w, err)
		return
	}
	out := make([]ownerResponse, 0, len(owners))
	for _, o := range owners {
		out = append(out, ownerResponse{
			UserID:        o.UserID,
			OwnershipRole: string(o.OwnershipRole),
			Status:        o.Status,
			AssignedAt:    o.AssignedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"owners": out})
}

type grantOwnerRequest struct {
	Email         string `json:"email"`
	OwnershipRole string `json:"ownership_role"` // "secondary" (co-owner) or "technical" (contributor)
}

// GrantOwner handles POST /applications/{id}/owners — FR-017 main flow.
func (h *ApplicationHandler) GrantOwner(w http.ResponseWriter, r *http.Request) {
	caller, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing authenticated caller")
		return
	}
	id := chi.URLParam(r, "id")

	var req grantOwnerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON")
		return
	}
	if req.Email == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "email is required")
		return
	}

	owner, err := h.svc.GrantCoOwner(r.Context(), id, caller.ID, req.Email, domain.OwnershipRole(req.OwnershipRole))
	if err != nil {
		writeApplicationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ownerResponse{
		UserID: owner.UserID, OwnershipRole: string(owner.OwnershipRole),
		Status: owner.Status, AssignedAt: owner.AssignedAt.Format("2006-01-02T15:04:05Z07:00"),
	})
}

// RevokeOwner handles DELETE /applications/{id}/owners/{userId} — FR-017
// alternative flow.
func (h *ApplicationHandler) RevokeOwner(w http.ResponseWriter, r *http.Request) {
	caller, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing authenticated caller")
		return
	}
	id := chi.URLParam(r, "id")
	targetUserID := chi.URLParam(r, "userId")

	if err := h.svc.RevokeCoOwner(r.Context(), id, caller.ID, targetUserID); err != nil {
		writeApplicationError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type initiateTransferRequest struct {
	Email string `json:"email"`
}

type transferResponse struct {
	ID            string  `json:"id"`
	ApplicationID string  `json:"application_id"`
	FromUserID    string  `json:"from_user_id"`
	ToUserID      string  `json:"to_user_id"`
	Status        string  `json:"status"`
	InitiatedAt   string  `json:"initiated_at"`
	ExpiresAt     string  `json:"expires_at"`
	ResolvedAt    *string `json:"resolved_at,omitempty"`
}

func toTransferResponse(t domain.OwnershipTransfer) transferResponse {
	resp := transferResponse{
		ID: t.ID, ApplicationID: t.ApplicationID, FromUserID: t.FromUserID, ToUserID: t.ToUserID,
		Status: string(t.Status), InitiatedAt: t.InitiatedAt.Format("2006-01-02T15:04:05Z07:00"),
		ExpiresAt: t.ExpiresAt.Format("2006-01-02T15:04:05Z07:00"),
	}
	if t.ResolvedAt != nil {
		resolved := t.ResolvedAt.Format("2006-01-02T15:04:05Z07:00")
		resp.ResolvedAt = &resolved
	}
	return resp
}

// InitiateTransfer handles POST /applications/{id}/ownership-transfer —
// FR-016 main flow steps 1-2.
func (h *ApplicationHandler) InitiateTransfer(w http.ResponseWriter, r *http.Request) {
	caller, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing authenticated caller")
		return
	}
	id := chi.URLParam(r, "id")

	var req initiateTransferRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be valid JSON")
		return
	}
	if req.Email == "" {
		writeError(w, http.StatusBadRequest, "missing_fields", "email is required")
		return
	}

	transfer, err := h.svc.InitiateTransfer(r.Context(), id, caller.ID, req.Email)
	if err != nil {
		writeApplicationError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toTransferResponse(transfer))
}

// GetPendingTransfer handles GET /applications/{id}/ownership-transfer.
//
// "No transfer currently pending" is the ordinary state of the vast
// majority of applications at any given time, not an exceptional one —
// unlike domain.ErrTransferNotFound's other caller (AcceptTransfer, where
// an unresolvable id genuinely is an error), so it's deliberately NOT
// surfaced as an HTTP 404 here. A 404 on every routine page load (found
// via real browser testing, not guessed: the admin portal calls this on
// every single application detail page view) is a worse API than a 200
// with a null payload for what is, for most applications most of the
// time, simply "there's nothing to report" — the same reasoning
// GetDeployment/LatestBuild elsewhere in this codebase do NOT follow,
// because a deployment/build genuinely either exists or the caller made a
// mistake asking; a pending transfer is different, closer to
// "is anyone currently on call" than "fetch this specific record".
func (h *ApplicationHandler) GetPendingTransfer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	transfer, err := h.svc.GetPendingTransfer(r.Context(), id)
	if errors.Is(err, domain.ErrTransferNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"transfer": nil})
		return
	}
	if err != nil {
		writeApplicationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"transfer": toTransferResponse(transfer)})
}

// AcceptTransfer handles POST /ownership-transfers/{transferId}/accept —
// FR-016 main flow steps 3-4.
func (h *ApplicationHandler) AcceptTransfer(w http.ResponseWriter, r *http.Request) {
	caller, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing authenticated caller")
		return
	}
	transferID := chi.URLParam(r, "transferId")

	owner, err := h.svc.AcceptTransfer(r.Context(), transferID, caller.ID)
	if err != nil {
		writeApplicationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ownerResponse{
		UserID: owner.UserID, OwnershipRole: string(owner.OwnershipRole),
		Status: owner.Status, AssignedAt: owner.AssignedAt.Format("2006-01-02T15:04:05Z07:00"),
	})
}

func writeApplicationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "application not found")
	case errors.Is(err, domain.ErrNameTaken):
		writeError(w, http.StatusConflict, "name_taken", err.Error())
	case errors.Is(err, domain.ErrInvalidName):
		writeError(w, http.StatusBadRequest, "invalid_name", err.Error())
	case errors.Is(err, domain.ErrDepartmentUnknown):
		writeError(w, http.StatusBadRequest, "unknown_department", err.Error())
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, http.StatusForbidden, "forbidden", err.Error())
	case errors.Is(err, domain.ErrInvalidLifecycleTransition):
		writeError(w, http.StatusConflict, "invalid_lifecycle_transition", err.Error())
	case errors.Is(err, domain.ErrNoDeploymentYAML):
		writeError(w, http.StatusBadRequest, "no_deployment_yaml", err.Error())
	case errors.Is(err, domain.ErrDatabaseChangeLosesData):
		writeError(w, http.StatusConflict, "database_change_loses_data", err.Error())
	case errors.Is(err, domain.ErrInvalidYAML):
		writeError(w, http.StatusBadRequest, "invalid_yaml", err.Error())
	case errors.Is(err, domain.ErrNotPrimaryOwner):
		writeError(w, http.StatusForbidden, "not_primary_owner", err.Error())
	case errors.Is(err, domain.ErrTargetUserUnknown):
		writeError(w, http.StatusNotFound, "target_user_unknown", err.Error())
	case errors.Is(err, domain.ErrTargetUserInactive):
		writeError(w, http.StatusConflict, "target_user_inactive", err.Error())
	case errors.Is(err, domain.ErrInvalidOwnershipRole):
		writeError(w, http.StatusBadRequest, "invalid_ownership_role", err.Error())
	case errors.Is(err, domain.ErrCoOwnerGrantNotFound):
		writeError(w, http.StatusNotFound, "co_owner_grant_not_found", err.Error())
	case errors.Is(err, domain.ErrTransferAlreadyPending):
		writeError(w, http.StatusConflict, "transfer_already_pending", err.Error())
	case errors.Is(err, domain.ErrTransferNotFound):
		writeError(w, http.StatusNotFound, "transfer_not_found", err.Error())
	case errors.Is(err, domain.ErrTransferNotPending):
		writeError(w, http.StatusConflict, "transfer_not_pending", err.Error())
	case errors.Is(err, domain.ErrTransferExpired):
		writeError(w, http.StatusConflict, "transfer_expired", err.Error())
	case errors.Is(err, domain.ErrNotTransferNominee):
		writeError(w, http.StatusForbidden, "not_transfer_nominee", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "unexpected error")
	}
}
