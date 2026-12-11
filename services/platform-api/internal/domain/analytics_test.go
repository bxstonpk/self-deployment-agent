package domain

import (
	"net/http"
	"strings"
	"testing"
)

func TestRouteTemplate(t *testing.T) {
	cases := map[string]string{
		"":                    "/",
		"/":                   "/",
		"/orders/123":         "/orders/:id",
		"/orders/123/items/9": "/orders/:id/items/:id",
		"/users/5e8224f5-f2da-4ab7-a004-3bb26dfe5837": "/users/:id",
		"/blobs/0123456789abcdef0123":                 "/blobs/:id",
		"/assets/index-BlMA96AH.js":                   "/assets/index-BlMA96AH.js",
		"/reports/daily":                              "/reports/daily",
		"/cafe":                                       "/cafe", // short hex-looking word, not an id
		"/t/" + strings.Repeat("x", 41):               "/t/:id",
	}
	for in, want := range cases {
		if got := RouteTemplate(in); got != want {
			t.Errorf("RouteTemplate(%q) = %q, want %q", in, got, want)
		}
	}
	if got := RouteTemplate("/" + strings.Repeat("a/", 300)); len(got) > maxRouteLength {
		t.Errorf("route not capped: %d characters", len(got))
	}
}

func TestClassifyRequest(t *testing.T) {
	nav := http.Header{"Sec-Fetch-Dest": {"document"}, "Accept": {"text/html,*/*"}}
	fetch := http.Header{"Sec-Fetch-Dest": {"empty"}, "Accept": {"application/json"}}
	oldBrowser := http.Header{"Accept": {"text/html,application/xhtml+xml"}}
	cases := []struct {
		method, path string
		h            http.Header
		want         RequestKind
	}{
		{http.MethodGet, "/", nav, RequestPage},
		{http.MethodGet, "/orders", oldBrowser, RequestPage},
		{http.MethodGet, "/assets/index-BlMA96AH.js", nav, RequestAsset},
		{http.MethodGet, "/fonts/sarabun.WOFF2", fetch, RequestAsset},
		{http.MethodGet, "/api/orders", fetch, RequestAPI},
		{http.MethodPost, "/", nav, RequestAPI}, // a form post is an action, not a page view
		{http.MethodGet, "/healthz", http.Header{}, RequestHealth},
		{http.MethodGet, "/api/health", fetch, RequestHealth},
		{http.MethodGet, "/session", http.Header{}, RequestAPI},
	}
	for _, c := range cases {
		if got := ClassifyRequest(c.method, c.path, c.h); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.method, c.path, got, c.want)
		}
	}
}
