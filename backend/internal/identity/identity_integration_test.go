package identity_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/identity/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
)

const (
	ownerEmail    = "owner@example.com"
	ownerPassword = "correct-horse-battery-1"
	csrfSecret    = "an-integration-test-csrf-secret-value"
)

type harness struct {
	t      *testing.T
	server *httptest.Server
	module *identity.Module
	pool   *pgxpool.Pool
}

func newHarness(t *testing.T, loginPerMinute int) *harness {
	t.Helper()

	pool := testsupport.Postgres(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	tokens, err := security.NewCSRFTokens(csrfSecret)
	if err != nil {
		t.Fatalf("NewCSRFTokens failed: %v", err)
	}

	store := cache.NewNoop()

	module, err := identity.New(identity.Dependencies{
		Pool:    pool,
		Cache:   store,
		Limiter: security.NewLimiter(store, log),
		CSRF: httpx.NewCSRF(httpx.CSRFConfig{
			Tokens:     tokens,
			CookieName: "csrf",
			Secure:     false,
		}),
		Config: config.Security{
			SessionCookieName: "sid",
			SessionIdleTTL:    time.Hour,
			SessionAbsolute:   24 * time.Hour,
			SessionSecure:     false,
			CSRFCookieName:    "csrf",
			CSRFSecret:        csrfSecret,
			Argon2Time:        1,
			Argon2MemoryKiB:   8 * 1024,
			Argon2Parallelism: 1,
			LoginPerMinute:    loginPerMinute,
		},
		Logger: log,
	})
	if err != nil {
		t.Fatalf("identity.New failed: %v", err)
	}

	handler := httpx.RequestID(httpx.WithLogger(log)(
		httpx.ClientIP(nil)(module.Routes()),
	))

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	return &harness{t: t, server: server, module: module, pool: pool}
}

func (h *harness) seedOwner() {
	h.t.Helper()

	_, err := h.module.Service.SeedOwner(h.t.Context(), app.SeedOwnerCommand{
		Email:       ownerEmail,
		Password:    ownerPassword,
		DisplayName: "Site Owner",
	})
	if err != nil {
		h.t.Fatalf("seeding the owner failed: %v", err)
	}
}

type client struct {
	t         *testing.T
	baseURL   string
	http      *http.Client
	csrfToken string
}

func (h *harness) client() *client {
	h.t.Helper()

	jar := newCookieJar(h.t)
	return &client{
		t:       h.t,
		baseURL: h.server.URL,
		http: &http.Client{
			Jar:     jar,
			Timeout: 30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *client) do(method, path, body string) *http.Response {
	c.t.Helper()

	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}

	req, err := http.NewRequestWithContext(c.t.Context(), method, c.baseURL+path, reader)
	if err != nil {
		c.t.Fatalf("building request failed: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrfToken != "" {
		req.Header.Set(httpx.CSRFHeaderName, c.csrfToken)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s failed: %v", method, path, err)
	}
	c.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func (c *client) login(email, password string) *http.Response {
	c.t.Helper()

	resp := c.do(http.MethodPost, "/login",
		`{"email":"`+email+`","password":"`+password+`"}`)

	if resp.StatusCode == http.StatusOK {
		var payload struct {
			Data struct {
				CSRFToken string `json:"csrf_token"`
			} `json:"data"`
		}
		decodeBody(c.t, resp, &payload)
		c.csrfToken = payload.Data.CSRFToken
	}
	return resp
}

func decodeBody(t *testing.T, resp *http.Response, target any) {
	t.Helper()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading response body failed: %v", err)
	}
	resp.Body = io.NopCloser(strings.NewReader(string(raw)))

	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decoding response body %q failed: %v", string(raw), err)
	}
}

func sessionCookie(t *testing.T, resp *http.Response) *http.Cookie {
	t.Helper()

	for _, cookie := range resp.Cookies() {
		if cookie.Name == "sid" {
			return cookie
		}
	}
	return nil
}

func TestLoginSucceedsAndIssuesAHardenedCookie(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	resp := h.client().login(ownerEmail, ownerPassword)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d, want 200", resp.StatusCode)
	}

	cookie := sessionCookie(t, resp)
	if cookie == nil {
		t.Fatal("login did not set a session cookie")
	}
	if !cookie.HttpOnly {
		t.Error("the session cookie is not HttpOnly")
	}
	if cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("session cookie SameSite = %v, want Strict", cookie.SameSite)
	}
	if cookie.Value == "" {
		t.Error("the session cookie is empty")
	}
	if strings.Contains(cookie.Value, ownerPassword) {
		t.Error("the session cookie contains the password")
	}

	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store on an authentication response", got)
	}
}

func TestSessionTokenIsNotStoredInPlaintext(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	resp := h.client().login(ownerEmail, ownerPassword)
	cookie := sessionCookie(t, resp)

	var count int
	err := h.pool.QueryRow(t.Context(),
		"SELECT count(*) FROM admin_sessions WHERE encode(token_hash, 'escape') = $1", cookie.Value).Scan(&count)
	if err != nil {
		t.Fatalf("querying sessions failed: %v", err)
	}
	if count != 0 {
		t.Error("the raw session token was found in the database")
	}

	var stored int
	if err := h.pool.QueryRow(t.Context(), "SELECT count(*) FROM admin_sessions").Scan(&stored); err != nil {
		t.Fatalf("counting sessions failed: %v", err)
	}
	if stored != 1 {
		t.Errorf("stored sessions = %d, want 1", stored)
	}
}

func TestPasswordIsStoredAsAnArgon2idHash(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	var hash string
	if err := h.pool.QueryRow(t.Context(),
		"SELECT password_hash FROM admin_users WHERE email = $1", ownerEmail).Scan(&hash); err != nil {
		t.Fatalf("querying the password hash failed: %v", err)
	}

	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Errorf("password_hash = %q, want an argon2id hash", hash)
	}
	if strings.Contains(hash, ownerPassword) {
		t.Error("the stored hash contains the plaintext password")
	}
}

func TestLoginRejectsWrongPasswordAndUnknownEmailIdentically(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	wrongPassword := h.client().login(ownerEmail, "wrong-password-entirely-1")
	unknownEmail := h.client().login("nobody@example.com", ownerPassword)

	if wrongPassword.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong password status = %d, want 401", wrongPassword.StatusCode)
	}
	if unknownEmail.StatusCode != http.StatusUnauthorized {
		t.Errorf("unknown email status = %d, want 401", unknownEmail.StatusCode)
	}

	var a, b httpx.Problem
	decodeBody(t, wrongPassword, &a)
	decodeBody(t, unknownEmail, &b)

	if a.Title != b.Title || a.Detail != b.Detail {
		t.Errorf("the two failure responses differ and leak which emails exist: %q vs %q", a.Detail, b.Detail)
	}
	if sessionCookie(t, wrongPassword) != nil {
		t.Error("a failed login set a session cookie")
	}
}

func TestProtectedEndpointRequiresASession(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	resp := h.client().do(http.MethodGet, "/me", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /me without a session = %d, want 401", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", got)
	}
}

func TestMeReturnsThePrincipalAndItsPermissions(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()
	c.login(ownerEmail, ownerPassword)

	resp := c.do(http.MethodGet, "/me", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /me = %d, want 200", resp.StatusCode)
	}

	var payload struct {
		Data struct {
			Email       string   `json:"email"`
			Role        string   `json:"role"`
			Permissions []string `json:"permissions"`
		} `json:"data"`
	}
	decodeBody(t, resp, &payload)

	if payload.Data.Email != ownerEmail {
		t.Errorf("email = %q, want %q", payload.Data.Email, ownerEmail)
	}
	if payload.Data.Role != "owner" {
		t.Errorf("role = %q, want \"owner\"", payload.Data.Role)
	}
	if len(payload.Data.Permissions) == 0 {
		t.Error("the owner was returned with no permissions")
	}
}

func TestUnsafeRequestWithoutCSRFHeaderIsRejected(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()
	c.login(ownerEmail, ownerPassword)

	withheld := c.csrfToken
	c.csrfToken = ""

	resp := c.do(http.MethodPost, "/logout", "")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("logout without a CSRF header = %d, want 403", resp.StatusCode)
	}

	c.csrfToken = withheld
	if resp := c.do(http.MethodPost, "/logout", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout with a CSRF header = %d, want 204", resp.StatusCode)
	}
}

func TestForgedCSRFTokenIsRejected(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()
	c.login(ownerEmail, ownerPassword)
	c.csrfToken = "forged-nonce.forged-signature"

	resp := c.do(http.MethodPost, "/logout", "")
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("logout with a forged CSRF token = %d, want 403", resp.StatusCode)
	}
}

func TestLogoutRevokesTheSessionImmediately(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()
	c.login(ownerEmail, ownerPassword)

	if resp := c.do(http.MethodPost, "/logout", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout = %d, want 204", resp.StatusCode)
	}

	var revoked int
	if err := h.pool.QueryRow(t.Context(),
		"SELECT count(*) FROM admin_sessions WHERE revoked_at IS NOT NULL").Scan(&revoked); err != nil {
		t.Fatalf("counting revoked sessions failed: %v", err)
	}
	if revoked != 1 {
		t.Errorf("revoked sessions = %d, want 1", revoked)
	}
}

func TestRevokedSessionTokenStopsWorkingEvenIfTheCookieIsReplayed(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()
	loginResp := c.login(ownerEmail, ownerPassword)
	stolen := sessionCookie(t, loginResp)

	if resp := c.do(http.MethodPost, "/logout", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout = %d, want 204", resp.StatusCode)
	}

	replay := h.client()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.server.URL+"/me", http.NoBody)
	if err != nil {
		t.Fatalf("building replay request failed: %v", err)
	}
	req.AddCookie(&http.Cookie{Name: "sid", Value: stolen.Value})

	resp, err := replay.http.Do(req)
	if err != nil {
		t.Fatalf("replay request failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("replaying a revoked session token = %d, want 401", resp.StatusCode)
	}
}

func TestLoginIsRateLimitedPerClient(t *testing.T) {
	h := newHarness(t, 3)
	h.seedOwner()

	c := h.client()
	for attempt := 1; attempt <= 3; attempt++ {
		if resp := c.login(ownerEmail, "wrong-password-entirely-1"); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d, want 401", attempt, resp.StatusCode)
		}
	}

	resp := c.login(ownerEmail, "wrong-password-entirely-1")
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("the fourth attempt = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Error("the rate limited response carries no Retry-After header")
	}

	correct := c.login(ownerEmail, ownerPassword)
	if correct.StatusCode != http.StatusTooManyRequests {
		t.Errorf("a correct password bypassed the rate limit with status %d", correct.StatusCode)
	}
}

func TestChangingThePasswordRevokesEverySession(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	first := h.client()
	first.login(ownerEmail, ownerPassword)

	second := h.client()
	second.login(ownerEmail, ownerPassword)

	resp := second.do(http.MethodPost, "/password",
		`{"current_password":"`+ownerPassword+`","new_password":"a-brand-new-secret-9"}`)
	if resp.StatusCode != http.StatusNoContent {
		var problem httpx.Problem
		decodeBody(t, resp, &problem)
		t.Fatalf("password change = %d (%s), want 204", resp.StatusCode, problem.Detail)
	}

	if check := first.do(http.MethodGet, "/me", ""); check.StatusCode != http.StatusUnauthorized {
		t.Errorf("the other session survived a password change with status %d", check.StatusCode)
	}

	fresh := h.client()
	if resp := fresh.login(ownerEmail, "a-brand-new-secret-9"); resp.StatusCode != http.StatusOK {
		t.Errorf("login with the new password = %d, want 200", resp.StatusCode)
	}
	if resp := h.client().login(ownerEmail, ownerPassword); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("login with the old password = %d, want 401", resp.StatusCode)
	}
}

func TestPasswordChangeEnforcesThePolicy(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()
	c.login(ownerEmail, ownerPassword)

	resp := c.do(http.MethodPost, "/password",
		`{"current_password":"`+ownerPassword+`","new_password":"short1"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("weak password = %d, want 422", resp.StatusCode)
	}

	var problem httpx.Problem
	decodeBody(t, resp, &problem)
	if len(problem.Errors) == 0 {
		t.Error("the validation response carries no field errors")
	}
	for _, fieldError := range problem.Errors {
		if fieldError.Field != "password" {
			t.Errorf("field error on %q, want \"password\"", fieldError.Field)
		}
	}
}

func TestPasswordChangeRequiresTheCurrentPassword(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()
	c.login(ownerEmail, ownerPassword)

	resp := c.do(http.MethodPost, "/password",
		`{"current_password":"not-the-current-one-1","new_password":"a-brand-new-secret-9"}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("password change with a wrong current password = %d, want 401", resp.StatusCode)
	}
}

func TestSeedingIsRefusedWhenAnAdministratorExists(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	_, err := h.module.Service.SeedOwner(t.Context(), app.SeedOwnerCommand{
		Email:       "second@example.com",
		Password:    ownerPassword,
		DisplayName: "Second",
	})
	if err == nil {
		t.Error("seeding succeeded although an administrator already exists")
	}
}

func TestSensitiveActionsAreAudited(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()
	c.login(ownerEmail, "wrong-password-entirely-1")
	c.login(ownerEmail, ownerPassword)
	c.do(http.MethodPost, "/logout", "")

	rows, err := h.pool.Query(t.Context(), "SELECT action FROM audit_logs ORDER BY created_at")
	if err != nil {
		t.Fatalf("querying audit logs failed: %v", err)
	}
	defer rows.Close()

	var actions []string
	for rows.Next() {
		var action string
		if err := rows.Scan(&action); err != nil {
			t.Fatalf("scanning audit log failed: %v", err)
		}
		actions = append(actions, action)
	}

	for _, want := range []string{
		app.ActionOwnerSeeded,
		app.ActionLoginFailed,
		app.ActionLoginSucceeded,
		app.ActionLogout,
	} {
		if !contains(actions, want) {
			t.Errorf("audit log does not contain %q; recorded: %v", want, actions)
		}
	}
}

func TestAuditLogsNeverStoreRawAddressesOrPasswords(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	h.client().login(ownerEmail, ownerPassword)

	rows, err := h.pool.Query(t.Context(), "SELECT coalesce(metadata::text, ''), coalesce(encode(ip_hash,'hex'), '') FROM audit_logs")
	if err != nil {
		t.Fatalf("querying audit logs failed: %v", err)
	}
	defer rows.Close()

	for rows.Next() {
		var metadata, ipHash string
		if err := rows.Scan(&metadata, &ipHash); err != nil {
			t.Fatalf("scanning audit log failed: %v", err)
		}
		if strings.Contains(metadata, ownerPassword) {
			t.Error("an audit entry contains the plaintext password")
		}
		if strings.Contains(ipHash, "127.0.0.1") || strings.Contains(metadata, "127.0.0.1") {
			t.Error("an audit entry contains a raw IP address")
		}
	}
}

func TestMalformedLoginBodyIsRejected(t *testing.T) {
	h := newHarness(t, 20)
	h.seedOwner()

	c := h.client()

	if resp := c.do(http.MethodPost, "/login", `{"email":`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("malformed JSON = %d, want 400", resp.StatusCode)
	}
	if resp := c.do(http.MethodPost, "/login", `{"email":"a@b.co","password":"x","extra":1}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown field = %d, want 400", resp.StatusCode)
	}
	if resp := c.do(http.MethodPost, "/login", `{"email":"","password":""}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("blank credentials = %d, want 422", resp.StatusCode)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
