package httpapi

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// devFrontendHandler redirects browser navigations to the Vite dev server while
// leaving API, extension, and non-HTML requests on the embedded application.
func devFrontendHandler(port string, fallback http.Handler) http.Handler {
	if port == "" {
		return fallback
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			acceptsHTML(r) && !reservedPath(r.URL.Path) {
			target := devFrontendURL(r, port)
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, target.String(), http.StatusTemporaryRedirect) // #nosec G710 -- target is built from r.Host, the current path/query and a configured dev port; dev-only
			return
		}
		fallback.ServeHTTP(w, r)
	})
}

func devFrontendURL(r *http.Request, port string) *url.URL {
	host := r.Host
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	if host == "" {
		host = "127.0.0.1"
	}
	return &url.URL{
		Scheme:   "http",
		Host:     net.JoinHostPort(host, port),
		Path:     r.URL.Path,
		RawQuery: r.URL.RawQuery,
	}
}

func acceptsHTML(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html")
}
