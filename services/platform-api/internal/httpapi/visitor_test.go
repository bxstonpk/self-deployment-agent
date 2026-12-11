package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"platform-api/internal/domain"
)

type recordingTraffic struct {
	mu     sync.Mutex
	events []domain.RequestEvent
}

func (r *recordingTraffic) Record(ev domain.RequestEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, ev)
}

// newRecordingProxy answers every request with the Cookie header the
// application received, and sets a cookie of the application's own.
func newRecordingProxy(t *testing.T) (*ProxyHandler, *recordingTraffic) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "app_session", Value: "s1", Path: "/"})
		if r.URL.Path == "/broken" {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = io.WriteString(w, r.Header.Get("Cookie"))
	}))
	t.Cleanup(upstream.Close)
	port, _ := strconv.Atoi(upstream.URL[strings.LastIndex(upstream.URL, ":")+1:])
	rec := &recordingTraffic{}
	h := NewProxyHandler(&fakeAppScale{port: port}, rec)
	h.upstreamHost = "127.0.0.1"
	return h, rec
}

func visitorSetCookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == visitorCookie {
			return c
		}
	}
	return nil
}

func TestProxy_IssuesAVisitorCookieOnceAndRecordsTheRequest(t *testing.T) {
	h, rec := newRecordingProxy(t)

	r := httptest.NewRequest(http.MethodGet, "/app/leave/api/orders/123?x=1", nil)
	r.RemoteAddr = "192.168.10.254:51000"
	w := httptest.NewRecorder()
	h.ServeApp(w, r)
	issued := visitorSetCookie(w.Result())
	if issued == nil || !validVisitorID(issued.Value) || !issued.HttpOnly || issued.Path != "/" {
		t.Fatalf("first request should get the visitor cookie, got %+v", w.Result().Cookies())
	}
	appCookie := false
	for _, c := range w.Result().Cookies() {
		appCookie = appCookie || c.Name == "app_session"
	}
	if !appCookie {
		t.Fatal("the application's own Set-Cookie was lost")
	}

	// The same browser again: no new cookie, same visitor, and the
	// application never sees the platform's cookie.
	r2 := httptest.NewRequest(http.MethodGet, "/app/leave/broken", nil)
	r2.Header.Set("Cookie", "app_session=s1; "+visitorCookie+"="+issued.Value+"; theme=dark")
	w2 := httptest.NewRecorder()
	h.ServeApp(w2, r2)
	if visitorSetCookie(w2.Result()) != nil {
		t.Fatal("a browser that sent its visitor cookie was given another")
	}
	if got := w2.Body.String(); got != "app_session=s1; theme=dark" {
		t.Fatalf("application saw Cookie %q", got)
	}

	if len(rec.events) != 2 {
		t.Fatalf("expected 2 recorded requests, got %d", len(rec.events))
	}
	first, second := rec.events[0], rec.events[1]
	if !first.NewVisitor || first.VisitorID != issued.Value || first.ClientIP != "192.168.10.254" ||
		first.Route != "/orders/:id" || first.Service != "api" || first.Kind != domain.RequestAPI ||
		first.Status != http.StatusOK || first.ApplicationID != "app-1" || first.At.IsZero() {
		t.Fatalf("first request recorded as %+v", first)
	}
	if second.NewVisitor || second.VisitorID != issued.Value || second.Status != http.StatusInternalServerError ||
		second.ResponseBytes != int64(len("app_session=s1; theme=dark")) {
		t.Fatalf("second request recorded as %+v", second)
	}
}

func TestProxy_ReplacesAForgedVisitorCookie(t *testing.T) {
	h, rec := newRecordingProxy(t)
	r := httptest.NewRequest(http.MethodGet, "/app/leave/", nil)
	r.Header.Set("Cookie", visitorCookie+"=not-ours")
	w := httptest.NewRecorder()
	h.ServeApp(w, r)
	if c := visitorSetCookie(w.Result()); c == nil || c.Value == "not-ours" {
		t.Fatal("an id the platform didn't issue should be replaced")
	}
	if !rec.events[0].NewVisitor {
		t.Fatal("a replaced id is a new visitor")
	}
}

func TestStripVisitorCookie(t *testing.T) {
	h := http.Header{}
	h.Add("Cookie", visitorCookie+"=abc")
	stripVisitorCookie(h)
	if _, ok := h["Cookie"]; ok {
		t.Fatalf("a Cookie header holding only the visitor cookie should go: %v", h)
	}
}
