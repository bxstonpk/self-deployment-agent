package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

// AccessHandler is user access control in the Portal (DEC-038):
// administrators and approver keys, for administrators only.
type AccessHandler struct {
	svc *service.AccessService
}

func NewAccessHandler(svc *service.AccessService) *AccessHandler { return &AccessHandler{svc: svc} }

func writeAccessError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrSessionRequired):
		writeError(w, http.StatusForbidden, "session_required", err.Error())
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, http.StatusForbidden, "forbidden", "only platform administrators can do this")
	case errors.Is(err, domain.ErrSetInSettings):
		writeError(w, http.StatusConflict, "set_in_settings", err.Error())
	case errors.Is(err, domain.ErrRevokeOwnAdmin):
		writeError(w, http.StatusBadRequest, "revoke_own_admin", err.Error())
	case errors.Is(err, domain.ErrAlreadyAdmin):
		writeError(w, http.StatusConflict, "already_admin", err.Error())
	case errors.Is(err, domain.ErrNotAdminGrant):
		writeError(w, http.StatusNotFound, "not_admin", err.Error())
	case errors.Is(err, domain.ErrBadApproverKey):
		writeError(w, http.StatusBadRequest, "bad_approver_key", err.Error())
	case errors.Is(err, domain.ErrApproverKeyExists):
		writeError(w, http.StatusConflict, "approver_key_exists", err.Error())
	case errors.Is(err, domain.ErrLastApproverKey):
		writeError(w, http.StatusConflict, "last_approver_key", err.Error())
	case errors.Is(err, domain.ErrApproverKeyUnknown):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "unexpected error")
	}
}

// Get is GET /admin/access.
func (h *AccessHandler) Get(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Overview(user)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// GrantAdmin is PUT /admin/access/admins/{id}.
func (h *AccessHandler) GrantAdmin(w http.ResponseWriter, r *http.Request) {
	user, cred, ok := caller(w, r)
	if !ok {
		return
	}
	target, err := h.svc.GrantAdmin(r.Context(), user, cred, chi.URLParam(r, "id"))
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": toAuthUser(target)})
}

// RevokeAdmin is DELETE /admin/access/admins/{id}.
func (h *AccessHandler) RevokeAdmin(w http.ResponseWriter, r *http.Request) {
	user, cred, ok := caller(w, r)
	if !ok {
		return
	}
	target, err := h.svc.RevokeAdmin(r.Context(), user, cred, chi.URLParam(r, "id"))
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": toAuthUser(target)})
}

// AddKey is POST /admin/access/keys {key, label}.
func (h *AccessHandler) AddKey(w http.ResponseWriter, r *http.Request) {
	user, cred, ok := caller(w, r)
	if !ok {
		return
	}
	var body struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "body must be JSON {key, label}")
		return
	}
	key, err := h.svc.AddApproverKey(r.Context(), user, cred, body.Key, body.Label)
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"key": key})
}

// RevokeKey is DELETE /admin/access/keys/{id}.
func (h *AccessHandler) RevokeKey(w http.ResponseWriter, r *http.Request) {
	user, cred, ok := caller(w, r)
	if !ok {
		return
	}
	key, err := h.svc.RevokeApproverKey(r.Context(), user, cred, chi.URLParam(r, "id"))
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"key": key})
}
