package platform

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
)

// ProxyHandler trusts only the immediate peer in an explicit allowlist. That
// peer MUST overwrite X-Real-IP. Never select the first X-Forwarded-For entry.
func ProxyHandler(next http.Handler, raw string) (http.Handler, error) {
	if strings.TrimSpace(raw) == "" {
		return next, nil
	}
	ranges := []netip.Prefix{}
	for _, s := range strings.Split(raw, ",") {
		p, e := netip.ParsePrefix(strings.TrimSpace(s))
		if e != nil || p.Bits() == 0 {
			return nil, fmt.Errorf("BROKA_TRUSTED_PROXIES requires explicit CIDR ranges")
		}
		ranges = append(ranges, p)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err == nil && len(r.Header.Values("X-Real-IP")) == 1 {
			for _, p := range ranges {
				if !p.Contains(peer.Addr().Unmap()) {
					continue
				}
				addr, e := netip.ParseAddr(r.Header.Get("X-Real-IP"))
				if e == nil && addr.Zone() == "" && !addr.IsUnspecified() && !addr.IsMulticast() {
					r = r.WithContext(r.Context())
					r.RemoteAddr = netip.AddrPortFrom(addr.Unmap(), peer.Port()).String()
				}
				break
			}
		}
		next.ServeHTTP(w, r)
	}), nil
}
