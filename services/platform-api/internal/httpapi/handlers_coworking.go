package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

// CoworkingHandler serves working together on an application (DEC-040):
//
//	GET  /applications/{id}/head                       where its versions stand (co-workers only)
//	GET  /applications/{id}/requests?all=true          its requests; active only by default
//	POST /applications/{id}/requests                   {"title","detail","page","assignee_email"}
//	POST /applications/{id}/requests/{requestId}/status {"status","note"}
//	GET  /requests/waiting                             what waits for the caller, every application
//
// and GuardUpload, around POST /applications/{id}/build and /dev: an
// upload names the build its folder started from in X-Base-Build, and is
// refused (409) if a co-worker's newer version would be replaced.
type CoworkingHandler struct {
	sources  *service.SourceHistoryService
	requests *service.RequestService
}

func NewCoworkingHandler(sources *service.SourceHistoryService, requests *service.RequestService) *CoworkingHandler {
	return &CoworkingHandler{sources: sources, requests: requests}
}

// BaseBuildHeader names the build an upload's folder started from.
const BaseBuildHeader = "X-Base-Build"

type headBuildResponse struct {
	BuildID         string    `json:"build_id"`
	ApplicationName string    `json:"application_name"`
	DevCopy         bool      `json:"dev_copy"`
	By              string    `json:"by"`
	At              time.Time `json:"at"`
}

func toHeadBuild(h *domain.HeadBuild) *headBuildResponse {
	if h == nil {
		return nil
	}
	return &headBuildResponse{BuildID: h.BuildID, ApplicationName: h.ApplicationName, DevCopy: h.DevCopy, By: h.By, At: h.At}
}

type coworkerResponse struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}

func writeCoworkingError(w http.ResponseWriter, err error) {
	var stale *domain.StaleBaseError
	switch {
	case errors.As(err, &stale):
		code := "newer_version"
		if stale.Building {
			code = "coworker_building"
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": map[string]string{"code": code, "message": stale.Error()},
			"head":  toHeadBuild(&stale.Head),
		})
	case errors.Is(err, domain.ErrUnknownBase):
		writeError(w, http.StatusBadRequest, "unknown_base", err.Error())
	case errors.Is(err, service.ErrNotACoworker):
		writeError(w, http.StatusForbidden, "not_a_coworker", err.Error())
	case errors.Is(err, domain.ErrRequestTitleRequired), errors.Is(err, domain.ErrRequestTooLong),
		errors.Is(err, domain.ErrRequestNoteRequired), errors.Is(err, domain.ErrRequestStatus),
		errors.Is(err, domain.ErrAssigneeNotCoworker):
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, domain.ErrRequestTransition):
		writeError(w, http.StatusConflict, "invalid_request_transition", err.Error())
	case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrApplicationNotFound):
		writeError(w, http.StatusNotFound, "not_found", "application or request not found")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "unexpected error")
	}
}

// GuardUpload wraps a build upload. Before it: the stale-version check.
// After a successful one: the other co-workers are told.
func (h *CoworkingHandler) GuardUpload(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok {
			next(w, r)
			return
		}
		id := chi.URLParam(r, "id")
		if err := h.sources.CheckBase(r.Context(), user, id, r.Header.Get(BaseBuildHeader)); err != nil {
			writeCoworkingError(w, err)
			return
		}
		started := time.Now().Add(-2 * time.Second)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next(rec, r)
		if rec.status < 300 {
			h.sources.AnnounceNewVersion(r.Context(), user, id, started)
		}
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (h *CoworkingHandler) Head(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	info, err := h.sources.Head(r.Context(), user, chi.URLParam(r, "id"))
	if err != nil {
		writeCoworkingError(w, err)
		return
	}
	building := make([]headBuildResponse, 0, len(info.Building))
	for i := range info.Building {
		building = append(building, *toHeadBuild(&info.Building[i]))
	}
	team := make([]coworkerResponse, 0, len(info.Coworkers))
	for _, c := range info.Coworkers {
		team = append(team, coworkerResponse{Email: c.Email, Role: string(c.Role)})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"application_id":   info.ApplicationID,
		"application_name": info.ApplicationName,
		"your_role":        string(info.Role),
		"head":             toHeadBuild(info.Head),
		"mine":             toHeadBuild(info.Mine),
		"building":         building,
		"coworkers":        team,
	})
}

type requestResponse struct {
	ID              string     `json:"id"`
	ApplicationID   string     `json:"application_id"`
	ApplicationName string     `json:"application_name"`
	Status          string     `json:"status"`
	Title           string     `json:"title"`
	Detail          string     `json:"detail"`
	Page            string     `json:"page"`
	RaisedByEmail   string     `json:"raised_by_email"`
	RaisedAt        time.Time  `json:"raised_at"`
	AssigneeEmail   string     `json:"assignee_email"`
	StartedByEmail  string     `json:"started_by_email,omitempty"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	ResolvedByEmail string     `json:"resolved_by_email,omitempty"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	ResolutionNote  string     `json:"resolution_note,omitempty"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func toRequestResponse(q domain.AppRequest) requestResponse {
	return requestResponse{ID: q.ID, ApplicationID: q.ApplicationID, ApplicationName: q.ApplicationName,
		Status: string(q.Status), Title: q.Title, Detail: q.Detail, Page: q.Page,
		RaisedByEmail: q.RaisedByEmail, RaisedAt: q.RaisedAt, AssigneeEmail: q.AssigneeEmail,
		StartedByEmail: q.StartedByEmail, StartedAt: q.StartedAt,
		ResolvedByEmail: q.ResolvedByEmail, ResolvedAt: q.ResolvedAt, ResolutionNote: q.ResolutionNote,
		UpdatedAt: q.UpdatedAt}
}

func writeRequests(w http.ResponseWriter, qs []domain.AppRequest) {
	out := make([]requestResponse, 0, len(qs))
	for _, q := range qs {
		out = append(out, toRequestResponse(q))
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": out})
}

func (h *CoworkingHandler) ListRequests(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	qs, err := h.requests.ForApplication(r.Context(), user, chi.URLParam(r, "id"), r.URL.Query().Get("all") == "true")
	if err != nil {
		writeCoworkingError(w, err)
		return
	}
	writeRequests(w, qs)
}

func (h *CoworkingHandler) Waiting(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	qs, err := h.requests.Waiting(r.Context(), user)
	if err != nil {
		writeCoworkingError(w, err)
		return
	}
	writeRequests(w, qs)
}

type raiseRequestBody struct {
	Title         string `json:"title"`
	Detail        string `json:"detail"`
	Page          string `json:"page"`
	AssigneeEmail string `json:"assignee_email"`
}

func (h *CoworkingHandler) RaiseRequest(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	var body raiseRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "request body must be JSON with at least a title")
		return
	}
	q, err := h.requests.Raise(r.Context(), user, chi.URLParam(r, "id"), domain.NewAppRequest{
		Title: body.Title, Detail: body.Detail, Page: body.Page, AssigneeEmail: body.AssigneeEmail})
	if err != nil {
		writeCoworkingError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toRequestResponse(q))
}

type moveRequestBody struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

func (h *CoworkingHandler) MoveRequest(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	var body moveRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", `request body must be JSON: {"status": ..., "note": ...}`)
		return
	}
	q, err := h.requests.Move(r.Context(), user, chi.URLParam(r, "id"), chi.URLParam(r, "requestId"),
		domain.RequestStatus(body.Status), body.Note)
	if err != nil {
		writeCoworkingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toRequestResponse(q))
}
