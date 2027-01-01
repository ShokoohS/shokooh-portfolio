package identity_test

import (
	"net/http/cookiejar"
	"testing"

	"golang.org/x/net/publicsuffix"
)

func newCookieJar(t *testing.T) *cookiejar.Jar {
	t.Helper()

	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		t.Fatalf("creating a cookie jar failed: %v", err)
	}
	return jar
}
