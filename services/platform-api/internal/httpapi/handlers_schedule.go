// Scheduled runs (DEC-036): an application's schedules, their runs, and
// Run now.
package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

type ScheduleHandler struct {
	svc *service.ScheduleService
}

func NewScheduleHandler(svc *service.ScheduleService) *ScheduleHandler {
	return &ScheduleHandler{svc: svc}
}

func writeScheduleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrScheduleRunning):
		writeError(w, http.StatusConflict, "schedule_running", err.Error())
	case errors.Is(err, domain.ErrScheduleNoDeploy):
		writeError(w, http.StatusConflict, "not_running", err.Error())
	case errors.Is(err, domain.ErrScheduleNotFound):
		writeError(w, http.StatusNotFound, "schedule_not_found", err.Error())
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, http.StatusForbidden, "forbidden", "only the application's owners can do this")
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "application not found")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", "unexpected error")
	}
}

// List: GET /applications/{id}/schedules
func (h *ScheduleHandler) List(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Overview(r.Context(), user, chi.URLParam(r, "id"))
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Run: POST /applications/{id}/schedules/{name}/run. The run goes on in the
// background; the answer is the run as recorded.
func (h *ScheduleHandler) Run(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	run, err := h.svc.RunNow(r.Context(), user, chi.URLParam(r, "id"), chi.URLParam(r, "name"))
	if err != nil {
		writeScheduleError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, run)
}
