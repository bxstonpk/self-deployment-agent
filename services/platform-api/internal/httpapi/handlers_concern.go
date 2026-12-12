package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

// ConcernHandler serves administrators' concerns about applications
// (DEC-034, service/concern_service.go):
//
//	POST /admin/applications/{id}/concerns          an administrator raises one
//	GET  /admin/concerns?status=                    every application's
//	POST /admin/concerns/{concernId}/close          {"note"}
//	POST /admin/concerns/{concernId}/reopen         {"note"}
//	GET  /applications/{id}/concerns?all=true       owners and admins; active only by default
//	POST /applications/{id}/concerns/{concernId}/acknowledge
//	POST /applications/{id}/concerns/{concernId}/fixed  {"note"}
type ConcernHandler struct {
	svc *service.ConcernService
}

func NewConcernHandler(svc *service.ConcernService) *ConcernHandler {
	return &ConcernHandler{svc: svc}
}

type concernResponse struct {
	ID              string     `json:"id"`
	ApplicationID   string     `json:"application_id"`
	ApplicationName string     `json:"application_name"`
	Severity        string     `json:"severity"`
	Status          string     `json:"status"`
	// BlocksProduction: a blocking concern that is still open or
	// acknowledged, so production deployments are refused.
	BlocksProduction    bool       `json:"blocks_production"`
	Title               string     `json:"title"`
	Detail              string     `json:"detail"`
	Where               string     `json:"where"`
	Environment         string     `json:"environment"`
	Service             string     `json:"service"`
	Method              string     `json:"method"`
	Route               string     `json:"route"`
	Evidence            string     `json:"evidence"`
	RaisedByEmail       string     `json:"raised_by_email"`
	RaisedAt            time.Time  `json:"raised_at"`
	AcknowledgedByEmail string     `json:"acknowledged_by_email,omitempty"`
	AcknowledgedAt      *time.Time `json:"acknowledged_at,omitempty"`
	FixedByEmail        string     `json:"fixed_by_email,omitempty"`
	FixedAt             *time.Time `json:"fixed_at,omitempty"`
	FixNote             string     `json:"fix_note,omitempty"`
	ClosedByEmail       string     `json:"closed_by_email,omitempty"`
	ClosedAt            *time.Time `json:"closed_at,omitempty"`
	CloseNote           string     `json:"close_note,omitempty"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

func toConcernResponse(c domain.AdminConcern) concernResponse {
	return concernResponse{
		ID: c.ID, ApplicationID: c.ApplicationID, ApplicationName: c.ApplicationName,
		Severity: string(c.Severity), Status: string(c.Status),
		BlocksProduction: c.Severity == domain.ConcernBlocking && c.Status.Active(),
		Title:            c.Title, Detail: c.Detail, Where: c.Where(),
		Environment: c.Environment, Service: c.Service, Method: c.Method, Route: c.Route, Evidence: c.Evidence,
		RaisedByEmail: c.RaisedByEmail, RaisedAt: c.RaisedAt,
		AcknowledgedByEmail: c.AcknowledgedByEmail, AcknowledgedAt: c.AcknowledgedAt,
		FixedByEmail: c.FixedByEmail, FixedAt: c.FixedAt, FixNote: c.FixNote,
		ClosedByEmail: c.ClosedByEmail, ClosedAt: c.ClosedAt, CloseNote: c.CloseNote,
		UpdatedAt: c.UpdatedAt,
	}
}

type concernListResponse struct {
	Concerns []concernResponse `json:"concerns"`
}

func toConcernList(cs []domain.AdminConcern) concernListResponse {
	out := concernListResponse{Concerns: make([]concernResponse, 0, len(cs))}
	for _, c := range cs {
		out.Concerns = append(out.Concerns, toConcernResponse(c))
	}
	return out
}

type raiseConcernRequest struct {
	Severity    string `json:"severity"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Environment string `json:"environment"`
	Service     string `json:"service"`
	Method      string `json:"method"`
	Route       string `json:"route"`
	Evidence    string `json:"evidence"`
}

type concernNoteRequest struct {
	Note string `json:"note"`
}

func writeConcernError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrConcernSeverity), errors.Is(err, domain.ErrConcernTitleRequired),
		errors.Is(err, domain.ErrConcernTooLong), errors.Is(err, domain.ErrConcernFixNote),
		errors.Is(err, domain.ErrInvalidEnvironment):
		writeError(w, http.StatusBadRequest, "invalid_concern", err.Error())
	case errors.Is(err, domain.ErrConcernTransition):
		writeError(w, http.StatusConflict, "invalid_concern_transition", err.Error())
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, http.StatusForbidden, "forbidden", "only the application's owners and platform administrators can do this")
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "application or concern not found")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "unexpected error")
	}
}

// decodeNote reads an optional {"note": ...}; an empty body is no note.
func decodeNote(r *http.Request) (string, bool) {
	var req concernNoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return "", errors.Is(err, io.EOF)
	}
	return req.Note, true
}

func (h *ConcernHandler) Raise(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	var req raiseConcernRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be JSON with at least a title")
		return
	}
	c, err := h.svc.Raise(r.Context(), user, chi.URLParam(r, "id"), domain.NewAdminConcern{
		Severity: domain.ConcernSeverity(req.Severity), Title: req.Title, Detail: req.Detail,
		Environment: req.Environment, Service: req.Service, Method: req.Method, Route: req.Route, Evidence: req.Evidence,
	})
	if err != nil {
		writeConcernError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toConcernResponse(c))
}

func (h *ConcernHandler) All(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	cs, err := h.svc.All(r.Context(), user, domain.ConcernStatus(r.URL.Query().Get("status")))
	if err != nil {
		writeConcernError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toConcernList(cs))
}

func (h *ConcernHandler) adminMove(w http.ResponseWriter, r *http.Request, reopen bool) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	note, ok := decodeNote(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_body", `request body must be JSON: {"note": "..."}`)
		return
	}
	move := h.svc.Close
	if reopen {
		move = h.svc.Reopen
	}
	c, err := move(r.Context(), user, chi.URLParam(r, "concernId"), note)
	if err != nil {
		writeConcernError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toConcernResponse(c))
}

func (h *ConcernHandler) Close(w http.ResponseWriter, r *http.Request)  { h.adminMove(w, r, false) }
func (h *ConcernHandler) Reopen(w http.ResponseWriter, r *http.Request) { h.adminMove(w, r, true) }

func (h *ConcernHandler) ForApplication(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	cs, err := h.svc.ForApplication(r.Context(), user, chi.URLParam(r, "id"), r.URL.Query().Get("all") == "true")
	if err != nil {
		writeConcernError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toConcernList(cs))
}

func (h *ConcernHandler) Acknowledge(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	c, err := h.svc.Acknowledge(r.Context(), user, chi.URLParam(r, "id"), chi.URLParam(r, "concernId"))
	if err != nil {
		writeConcernError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toConcernResponse(c))
}

func (h *ConcernHandler) Fixed(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	note, ok := decodeNote(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_body", `request body must be JSON: {"note": "what was fixed"}`)
		return
	}
	c, err := h.svc.MarkFixed(r.Context(), user, chi.URLParam(r, "id"), chi.URLParam(r, "concernId"), note)
	if err != nil {
		writeConcernError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toConcernResponse(c))
}
