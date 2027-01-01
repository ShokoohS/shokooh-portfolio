package httpx

import (
	"context"
	"net"
	"net/http"
	"strings"
)

const clientIPKey contextKey = 2

type TrustedProxies struct {
	networks []*net.IPNet
}

func ParseTrustedProxies(cidrs []string) (*TrustedProxies, []error) {
	var (
		networks []*net.IPNet
		errs     []error
	)

	for _, raw := range cidrs {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			if ip := net.ParseIP(entry); ip != nil {
				bits := 32
				if ip.To4() == nil {
					bits = 128
				}
				networks = append(networks, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
				continue
			}
		}
		_, network, err := net.ParseCIDR(entry)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		networks = append(networks, network)
	}

	return &TrustedProxies{networks: networks}, errs
}

func (t *TrustedProxies) trusts(ip net.IP) bool {
	if t == nil || ip == nil {
		return false
	}
	for _, network := range t.networks {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func ClientIP(trusted *TrustedProxies) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := resolveClientIP(r, trusted)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientIPKey, ip)))
		})
	}
}

func resolveClientIP(r *http.Request, trusted *TrustedProxies) string {
	peer := peerIP(r.RemoteAddr)
	if peer == nil || !trusted.trusts(peer) {
		return ipString(peer)
	}

	forwarded := r.Header.Get("X-Forwarded-For")
	if forwarded == "" {
		return ipString(peer)
	}

	hops := strings.Split(forwarded, ",")
	for i := len(hops) - 1; i >= 0; i-- {
		candidate := net.ParseIP(strings.TrimSpace(hops[i]))
		if candidate == nil {
			return ipString(peer)
		}
		if !trusted.trusts(candidate) {
			return candidate.String()
		}
	}

	return ipString(peer)
}

func peerIP(remoteAddr string) net.IP {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	return net.ParseIP(strings.Trim(host, "[]"))
}

func ipString(ip net.IP) string {
	if ip == nil {
		return ""
	}
	return ip.String()
}

func ClientIPFrom(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey).(string)
	return ip
}
