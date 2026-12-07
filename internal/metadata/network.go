package metadata

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	errUnsafeURL        = errors.New("metadata destination is not allowed")
	errResolutionFailed = errors.New("metadata destination resolution failed")
)

var providerOrigins = map[string]string{
	"openlibrary": "https://openlibrary.org",
	"googlebooks": "https://www.googleapis.com",
	"neodb":       "https://neodb.social",
	"hardcover":   "https://api.hardcover.app",
	"crossref":    "https://api.crossref.org",
	"openbd":      "https://api.openbd.jp",
	"douban":      "https://book.douban.com",
	"goodreads":   "https://www.goodreads.com",
	"amazon":      "https://www.amazon.com",
}

// Some providers redirect a detail page to a separate mobile origin.
var providerRedirectHosts = map[string][]string{
	"douban":    {"m.douban.com"},
	"goodreads": {"goodreads.com"},
}

var coverHosts = map[string][]string{
	"openlibrary": {"covers.openlibrary.org"},
	"googlebooks": {"books.google.com", "books.googleusercontent.com"},
	"neodb":       {"neodb.social", "neodb-cdn.b0.upaiyun.com"},
	"hardcover":   {"assets.hardcover.app"},
	"openbd":      {"cover.openbd.jp"},
	"douban": {
		"img1.doubanio.com", "img2.doubanio.com", "img3.doubanio.com", "img4.doubanio.com", "img5.doubanio.com",
		"img6.doubanio.com", "img7.doubanio.com", "img8.doubanio.com", "img9.doubanio.com",
	},
	"goodreads": {"i.gr-assets.com", "images.gr-assets.com", "s.gr-assets.com", "m.media-amazon.com"},
	"amazon":    {"m.media-amazon.com", "images-na.ssl-images-amazon.com", "images.amazon.com"},
}

type networkPolicy struct {
	provider        string
	base            *url.URL
	explicit        bool
	cover           bool
	proxy           *url.URL
	coverUserAgent  string
	coverReferer    string
	extraCoverHosts []string
	lookup          func(context.Context, string) ([]net.IPAddr, error)
	dial            func(context.Context, string, string) (net.Conn, error)
}

// applySettings layers administrator-tunable options onto the policy. The
// built-in origin/host gates stay untouched; extra cover hosts are appended to
// the allowlist and never replace it.
func (p *networkPolicy) applySettings(settings MetadataSettings) {
	p.proxy = nil
	if raw := strings.TrimSpace(settings.Proxy); raw != "" {
		if parsed, err := url.Parse(raw); err == nil && parsed.Host != "" &&
			(parsed.Scheme == "http" || parsed.Scheme == "https" || parsed.Scheme == "socks5") {
			p.proxy = parsed
		}
	}
	p.coverUserAgent = strings.TrimSpace(settings.CoverUserAgent)
	p.coverReferer = strings.TrimSpace(settings.CoverReferer)
	p.extraCoverHosts = nil
	for _, hosts := range settings.CoverHosts {
		for _, host := range hosts {
			if host = strings.TrimSpace(host); host != "" {
				p.extraCoverHosts = append(p.extraCoverHosts, host)
			}
		}
	}
}

type privateOriginKey struct{}

type policyTransport struct {
	policy    networkPolicy
	transport *http.Transport
}

func (t *policyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	private := req.URL != nil && t.policy.privateInstance(req.URL)
	if t.policy.proxy != nil {
		// With a proxy the transport dials the proxy, not the destination, so
		// the DialContext IP checks only cover the proxy. Re-validate the real
		// target here so a proxy can never bypass the private-address gate.
		if err := t.policy.validateProxyTarget(req); err != nil {
			return nil, err
		}
	}
	ctx := context.WithValue(req.Context(), privateOriginKey{}, private)
	return t.transport.RoundTrip(req.WithContext(ctx))
}

// validateProxyTarget resolves the request's own host and requires every
// answer to be a public IP. It keeps validate/publicIP as the single gate even
// when the connection is tunnelled through a proxy.
func (p networkPolicy) validateProxyTarget(req *http.Request) error {
	u := req.URL
	if u == nil {
		return errUnsafeURL
	}
	if err := p.validate(u); err != nil {
		return err
	}
	if p.privateInstance(u) {
		return nil
	}
	host := u.Hostname()
	if host == "" {
		return errUnsafeURL
	}
	lookup := p.lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupIPAddr
	}
	ips, err := lookup(req.Context(), host)
	if err != nil || len(ips) == 0 {
		return errUnsafeURL
	}
	for _, addr := range ips {
		if !publicIP(addr.IP) {
			return errUnsafeURL
		}
	}
	return nil
}

func parseBase(provider string, base *string) (*url.URL, error) {
	raw, known := providerOrigins[provider]
	if !known {
		return nil, ErrInvalid
	}
	if base != nil {
		if provider != "neodb" {
			return nil, ErrInvalid
		}
		raw = strings.TrimSpace(*base)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" ||
		u.Fragment != "" || u.Opaque != "" || (u.Path != "" && u.Path != "/") ||
		(u.Scheme != "https" && !(provider == "neodb" && base != nil && u.Scheme == "http")) {
		return nil, ErrInvalid
	}
	if strings.ContainsAny(u.Host, "\\\r\n\t%") || strings.HasSuffix(u.Host, ":") {
		return nil, ErrInvalid
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return nil, ErrInvalid
		}
	}
	u.Path = ""
	return u, nil
}

func (p networkPolicy) privateInstance(u *url.URL) bool {
	return p.provider == "neodb" && p.explicit && sameOrigin(u, p.base)
}

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host)
}

func (p networkPolicy) allowedOrigin(u *url.URL) bool {
	if sameOrigin(u, p.base) {
		return true
	}
	for _, host := range providerRedirectHosts[p.provider] {
		if u.Scheme == "https" && strings.EqualFold(u.Hostname(), host) {
			return true
		}
	}
	return false
}

func (p networkPolicy) validate(u *url.URL) error {
	if u == nil || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.Hostname() == "" ||
		strings.ContainsAny(u.Host, "\\\r\n\t%") {
		return errUnsafeURL
	}
	if p.privateInstance(u) {
		return nil
	}
	if u.Scheme != "https" || (u.Port() != "" && u.Port() != "443") {
		return errUnsafeURL
	}
	if !p.cover {
		if p.allowedOrigin(u) {
			return nil
		}
		return errUnsafeURL
	}
	for _, host := range coverHosts[p.provider] {
		if strings.EqualFold(u.Hostname(), host) {
			return nil
		}
	}
	// Administrator-configured hosts are appended, never substituted.
	for _, host := range p.extraCoverHosts {
		if strings.EqualFold(u.Hostname(), host) {
			return nil
		}
	}
	return errUnsafeURL
}

func publicIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "2002::/16", "64:ff9b::/96",
	} {
		if netip.MustParsePrefix(prefix).Contains(addr) {
			return false
		}
	}
	return true
}

func (p networkPolicy) client() *http.Client {
	lookup := p.lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupIPAddr
	}
	dial := p.dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 4 * time.Second}).DialContext
	}
	transport := &http.Transport{
		Proxy: p.proxyFunc(), TLSHandshakeTimeout: 4 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second, DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, errUnsafeURL
			}
			ips, err := lookup(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, errResolutionFailed
			}
			// With a proxy, DialContext sees the proxy host rather than the
			// request target; validateProxyTarget re-checks the target on every
			// RoundTrip, including redirects. Skip publicIP checks for the proxy
			// itself so an internal/loopback proxy remains usable.
			if p.proxy == nil {
				// DialContext receives only host and port; retain the request's scheme
				// so the private-instance exception cannot cross origins on redirects.
				privateOrigin, _ := ctx.Value(privateOriginKey{}).(bool)
				private := privateOrigin && p.provider == "neodb" && p.explicit &&
					strings.EqualFold(host, p.base.Hostname()) &&
					port == effectivePort(p.base)
				for _, ip := range ips {
					if !private && !publicIP(ip.IP) {
						return nil, errUnsafeURL
					}
				}
			}
			// Dial validated addresses, not the hostname, to prevent DNS rebinding.
			// Prefer IPv4 because many containers have no IPv6 route, then fall back.
			var lastErr error
			for _, family := range []bool{true, false} {
				for _, ip := range ips {
					if (ip.IP.To4() != nil) != family {
						continue
					}
					conn, err := dial(ctx, network, net.JoinHostPort(ip.IP.String(), port))
					if err == nil {
						return conn, nil
					}
					lastErr = err
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
				}
			}
			return nil, lastErr
		},
	}
	return &http.Client{
		Transport: &policyTransport{policy: p, transport: transport}, Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errUnsafeURL
			}
			if !p.cover && !p.allowedOrigin(req.URL) {
				return errUnsafeURL
			}
			return p.validate(req.URL)
		},
	}
}

// proxyFunc returns nil when no proxy is configured, preserving the exact
// default transport behaviour.
func (p networkPolicy) proxyFunc() func(*http.Request) (*url.URL, error) {
	if p.proxy == nil {
		return nil
	}
	return http.ProxyURL(p.proxy)
}

func effectivePort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}
