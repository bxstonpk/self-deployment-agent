package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/http"
	"strings"
)

// The platform's visitor cookie: a random id the proxy gives a browser the
// first time it reaches any deployed application, so the analytics history
// can tell browsers apart without anyone signing in. Every request on the
// LAN arrives from the router's address, so the IP can't do this.
//
// It identifies a browser, not a person: another browser, a private
// window or cleared cookies is a new visitor. It is HttpOnly (no page
// script reads it), sent to every application on the platform's address
// (Path=/, so one browser is one visitor across applications), and taken
// off the request before it reaches the application.
const (
	visitorCookie = "cp_vid"
	// visitorMaxAge is 400 days, the longest a browser keeps a cookie.
	visitorMaxAge = 400 * 24 * 60 * 60
	visitorIDLen  = 22 // 16 random bytes, base64url without padding
)

// visitorFrom returns the browser's visitor id, or a new one (isNew) when
// it sent none or one that isn't the platform's.
func visitorFrom(r *http.Request) (id string, isNew bool) {
	if c, err := r.Cookie(visitorCookie); err == nil && validVisitorID(c.Value) {
		return c.Value, false
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:]), true
}

func validVisitorID(v string) bool {
	if len(v) != visitorIDLen {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(v)
	return err == nil
}

func setVisitorCookie(w http.ResponseWriter, id string) {
	http.SetCookie(w, &http.Cookie{
		Name: visitorCookie, Value: id, Path: "/", MaxAge: visitorMaxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
}

// stripVisitorCookie removes the platform's cookie from a request going to
// an application, leaving the application's own cookies exactly as sent.
func stripVisitorCookie(h http.Header) {
	lines := h.Values("Cookie")
	if len(lines) == 0 {
		return
	}
	h.Del("Cookie")
	for _, line := range lines {
		var kept []string
		for _, part := range strings.Split(line, ";") {
			name, _, _ := strings.Cut(strings.TrimSpace(part), "=")
			if name == visitorCookie {
				continue
			}
			if p := strings.TrimSpace(part); p != "" {
				kept = append(kept, p)
			}
		}
		if len(kept) > 0 {
			h.Add("Cookie", strings.Join(kept, "; "))
		}
	}
}

// clientIP is the address the request came from. The router's RealIP
// middleware has already put the gateway's X-Real-IP there.
func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}
