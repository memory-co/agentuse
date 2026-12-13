package proxy

import (
	"net/http"
	"net/url"
	"strings"
)

const (
	pathPrefix        = "/proxy/"
	pathSessionCookie = "agentuse-preview"
)

func originHost(host, scheme string) string {
	host = strings.ToLower(host)
	if scheme == "https" {
		return strings.TrimSuffix(host, ":443")
	}
	return strings.TrimSuffix(host, ":80")
}

// Without an explicit public URL the listener may be bound to localhost or
// all interfaces. Use relative links and require the browser's actual Host.
func (s *Server) MainOrigin(r *http.Request) string {
	if s.origin != "" {
		return s.origin
	}
	scheme := "http"
	if r.TLS != nil || strings.HasPrefix(r.Header.Get("Origin"), "https://") {
		scheme = "https"
	}
	return scheme + "://" + originHost(r.Host, scheme)
}

func (s *Server) previewPath(id string) string {
	if s.domain != "" {
		return "/"
	}
	return s.basePath + pathPrefix + id + "/"
}

func (s *Server) cookieName() string {
	if s.domain == "" {
		return pathSessionCookie
	}
	return sessionCookie
}

// Match only the reserved path. Keep the escaped suffix and query intact
// so the upstream can distinguish an encoded slash from a path separator.
func (s *Server) servePath(w http.ResponseWriter, r *http.Request) bool {
	raw := r.URL.EscapedPath()
	// Ingress may already have removed the site's base path.
	if strings.HasPrefix(raw, s.basePath+pathPrefix) {
		raw = strings.TrimPrefix(raw, s.basePath)
	}
	rest, ok := strings.CutPrefix(raw, pathPrefix)
	if !ok {
		return false
	}
	id, _, slash := strings.Cut(rest, "/")
	if len(id) != 32 || !hostLabel.MatchString(id) {
		http.NotFound(w, r)
		return true
	}
	if !slash {
		to := s.previewPath(id)
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusPermanentRedirect)
		return true
	}
	next := r.Clone(r.Context())
	next.URL.RawPath = strings.TrimPrefix(raw, pathPrefix+id)
	next.URL.Path, _ = url.PathUnescape(next.URL.RawPath)
	s.serveEntry(w, next, id)
	return true
}

// Prefix application cookie names as well as paths. Browsers send all
// matching parent cookies, including login and ingress cookies, to /proxy/.
func appCookiePrefix(id string) string { return "au-" + id + "-" }

func (s *Server) scopeResponse(h http.Header, r *http.Request, id string) {
	if !s.pathNoReferrer {
		// Keep the browser's Origin on same-origin POSTs without leaking the preview URL to other sites.
		h.Set("Referrer-Policy", "same-origin")
	}
	if s.pathSandbox {
		h.Add("Content-Security-Policy", "sandbox allow-scripts allow-forms")
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	for _, key := range []string{"Clear-Site-Data", "Strict-Transport-Security", "Alt-Svc", "Report-To", "Reporting-Endpoints", "NEL", "Link", "Refresh", "WWW-Authenticate"} {
		h.Del(key)
	}
	location := h.Get("Location")
	if location == "" {
		return
	}
	dest, err := url.Parse(location)
	if err != nil || dest.Opaque != "" {
		return
	}
	base, err := url.Parse(s.MainOrigin(r))
	if err != nil {
		h.Del("Location")
		return
	}
	base.Path, base.RawPath = r.URL.Path, r.URL.RawPath
	dest = base.ResolveReference(dest)
	if dest.Scheme != base.Scheme || !strings.EqualFold(dest.Host, base.Host) {
		return
	}
	prefix := strings.TrimSuffix(s.previewPath(id), "/")
	target := dest.RequestURI()
	if !strings.HasPrefix(dest.EscapedPath(), prefix+"/") {
		target = prefix + target
	}
	if dest.Fragment != "" {
		target += "#" + dest.EscapedFragment()
	}
	h.Set("Location", target)
}
