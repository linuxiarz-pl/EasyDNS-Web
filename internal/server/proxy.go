package server

import (
	"net/http"
	"net/netip"
	"strings"
)

// peerAddr is the address of the TCP connection, never a header value.
func peerAddr(r *http.Request) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	return ap.Addr().Unmap().WithZone(""), true
}
func (a *auth) trusts(ip netip.Addr) bool {
	for _, p := range a.proxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
func (a *auth) fromTrustedProxy(r *http.Request) bool {
	ip, ok := peerAddr(r)
	return ok && a.trusts(ip)
}

// clientKey identifies the client for the login limit. X-Forwarded-For is
// read only from a configured proxy, right to left, so a client cannot choose
// its own address by sending the header. IPv6 clients count per /64.
func (a *auth) clientKey(r *http.Request) string {
	ip, ok := peerAddr(r)
	if !ok {
		return r.RemoteAddr
	}
	if a.trusts(ip) {
		hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		for i := len(hops) - 1; i >= 0; i-- {
			hop, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
			if err != nil {
				break
			}
			ip = hop.Unmap().WithZone("")
			if !a.trusts(ip) {
				break
			}
		}
	}
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

// isHTTPS reports whether the browser's connection is encrypted, as far as the
// panel can know: directly, or because a trusted proxy says so.
func (a *auth) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return a.fromTrustedProxy(r) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// secureCookies: the explicit setting, or HTTPS detected through the proxy.
func (a *auth) secureCookies(r *http.Request) bool { return a.secure || a.isHTTPS(r) }

// unknownProxy: forwarding headers arrive from an address nobody configured.
// Every visitor then shares one login limit.
func (a *auth) unknownProxy(r *http.Request) bool {
	return !a.fromTrustedProxy(r) && (r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Proto") != "")
}
