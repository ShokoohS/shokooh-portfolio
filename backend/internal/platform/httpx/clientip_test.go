package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func resolve(t *testing.T, trustedCIDRs []string, remoteAddr, forwardedFor string) string {
	t.Helper()

	trusted, errs := ParseTrustedProxies(trustedCIDRs)
	if len(errs) > 0 {
		t.Fatalf("ParseTrustedProxies(%v) returned errors: %v", trustedCIDRs, errs)
	}

	var captured string
	handler := ClientIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		captured = ClientIPFrom(r.Context())
	}))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", forwardedFor)
	}

	handler.ServeHTTP(httptest.NewRecorder(), req)
	return captured
}

func TestForwardedHeaderIsIgnoredFromUntrustedPeers(t *testing.T) {
	got := resolve(t, nil, "203.0.113.9:44321", "1.2.3.4")
	if got != "203.0.113.9" {
		t.Errorf("client ip = %q, want the socket peer 203.0.113.9; a spoofed header was trusted", got)
	}
}

func TestForwardedHeaderIsHonouredFromTrustedProxy(t *testing.T) {
	got := resolve(t, []string{"10.0.0.0/8"}, "10.0.0.5:44321", "198.51.100.23")
	if got != "198.51.100.23" {
		t.Errorf("client ip = %q, want 198.51.100.23", got)
	}
}

func TestRightmostUntrustedHopWins(t *testing.T) {
	got := resolve(t, []string{"10.0.0.0/8"}, "10.0.0.5:1", "198.51.100.23, 10.0.0.9")
	if got != "198.51.100.23" {
		t.Errorf("client ip = %q, want 198.51.100.23", got)
	}
}

func TestSpoofedPrefixCannotDisplaceTheRealClient(t *testing.T) {
	got := resolve(t, []string{"10.0.0.0/8"}, "10.0.0.5:1", "1.1.1.1, 198.51.100.23")
	if got != "198.51.100.23" {
		t.Errorf("client ip = %q, want 198.51.100.23; a client-supplied prefix was trusted", got)
	}
}

func TestMalformedForwardedValueFallsBackToPeer(t *testing.T) {
	got := resolve(t, []string{"10.0.0.0/8"}, "10.0.0.5:1", "not-an-ip")
	if got != "10.0.0.5" {
		t.Errorf("client ip = %q, want the peer 10.0.0.5", got)
	}
}

func TestBareProxyAddressIsAccepted(t *testing.T) {
	got := resolve(t, []string{"10.0.0.5"}, "10.0.0.5:1", "198.51.100.23")
	if got != "198.51.100.23" {
		t.Errorf("client ip = %q, want 198.51.100.23", got)
	}
}

func TestIPv6PeerIsParsed(t *testing.T) {
	got := resolve(t, nil, "[2001:db8::1]:44321", "1.2.3.4")
	if got != "2001:db8::1" {
		t.Errorf("client ip = %q, want 2001:db8::1", got)
	}
}

func TestInvalidTrustedProxyEntriesAreReported(t *testing.T) {
	_, errs := ParseTrustedProxies([]string{"10.0.0.0/8", "nonsense", "999.1.1.1/24"})
	if len(errs) != 2 {
		t.Errorf("ParseTrustedProxies returned %d errors, want 2", len(errs))
	}
}
