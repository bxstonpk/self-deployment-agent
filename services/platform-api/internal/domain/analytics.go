package domain

import (
	"net/http"
	"path"
	"strings"
	"time"
)

// RequestKind says what a request was for, so the history view can count
// what people did rather than every file a page loaded.
type RequestKind string

const (
	// RequestPage is a browser opening a page (an HTML navigation).
	RequestPage RequestKind = "page"
	// RequestAPI is everything a page or a program asks of a service.
	RequestAPI RequestKind = "api"
	// RequestAsset is a static file: scripts, styles, fonts, images.
	RequestAsset RequestKind = "asset"
	// RequestHealth is a health or readiness probe.
	RequestHealth RequestKind = "health"
)

// RequestEvent is one request the proxy forwarded, as the analytics
// history keeps it.
type RequestEvent struct {
	At            time.Time
	ApplicationID string
	Service       string
	Environment   Environment
	// VisitorID is the browser's platform cookie. NewVisitor is true when
	// the request arrived without one and the proxy issued it.
	VisitorID     string
	NewVisitor    bool
	ClientIP      string
	Method        string
	Route         string
	Kind          RequestKind
	Status        int
	Latency       time.Duration
	ResponseBytes int64
}

// HostSample is one reading of the platform host's own CPU and memory.
type HostSample struct {
	SampledAt   time.Time
	CPUPercent  float64
	MemoryUsed  int64
	MemoryTotal int64
	Load1       float64
}

// maxRouteLength keeps one odd URL from becoming an unbounded row.
const maxRouteLength = 256

// RouteTemplate turns a path into the route it belongs to: segments that
// identify one record (numbers, UUIDs, long hex or opaque tokens) become
// ":id", so /orders/123 and /orders/456 count as the same route. The query
// string is never part of it.
func RouteTemplate(p string) string {
	if p == "" {
		return "/"
	}
	segments := strings.Split(p, "/")
	for i, s := range segments {
		if isIdentifierSegment(s) {
			segments[i] = ":id"
		}
	}
	out := strings.Join(segments, "/")
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	if len(out) > maxRouteLength {
		out = out[:maxRouteLength]
	}
	return out
}

func isIdentifierSegment(s string) bool {
	if s == "" {
		return false
	}
	if len(s) > 40 {
		return true
	}
	digits, hex := true, true
	for _, c := range s {
		isDigit := c >= '0' && c <= '9'
		isHex := isDigit || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isDigit {
			digits = false
		}
		if !isHex && c != '-' {
			hex = false
		}
	}
	if digits {
		return true
	}
	// A UUID, or a hex hash/object id of 16+ characters.
	return hex && len(strings.ReplaceAll(s, "-", "")) >= 16
}

var assetExtensions = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".map": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true, ".ico": true,
	".webp": true, ".avif": true, ".bmp": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".eot": true,
	".webmanifest": true, ".mp4": true, ".webm": true, ".mp3": true, ".wav": true,
}

var healthNames = map[string]bool{
	"health": true, "healthz": true, "healthcheck": true, "readyz": true, "livez": true,
}

// ClassifyRequest decides a request's kind from its method, its path
// inside the service, and the headers a browser sends with a navigation.
func ClassifyRequest(method, p string, h http.Header) RequestKind {
	base := strings.ToLower(path.Base(p))
	if healthNames[base] {
		return RequestHealth
	}
	if assetExtensions[path.Ext(base)] {
		return RequestAsset
	}
	if method == http.MethodGet || method == http.MethodHead {
		if dest := h.Get("Sec-Fetch-Dest"); dest == "document" || dest == "iframe" {
			return RequestPage
		}
		if h.Get("Sec-Fetch-Dest") == "" && strings.Contains(h.Get("Accept"), "text/html") {
			return RequestPage
		}
	}
	return RequestAPI
}
