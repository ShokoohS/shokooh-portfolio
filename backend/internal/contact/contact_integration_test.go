package contact_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/contact"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/email"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/security"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
)

type recordingSender struct {
	mu       sync.Mutex
	sent     []email.Message
	failFor  int
	attempts int
	disabled bool
}

func (s *recordingSender) Send(_ context.Context, message email.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.attempts++
	if s.attempts <= s.failFor {
		return errors.New("simulated smtp failure")
	}
	s.sent = append(s.sent, message)
	return nil
}

func (s *recordingSender) DefaultRecipient() string { return "owner@example.com" }

func (s *recordingSender) Enabled() bool { return !s.disabled }

func (s *recordingSender) delivered() []email.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]email.Message(nil), s.sent...)
}

type harness struct {
	t      *testing.T
	pool   *pgxpool.Pool
	public *httptest.Server
	admin  *httptest.Server
	module *contact.Module
	sender *recordingSender
}

func newHarness(t *testing.T, perHour int, sender *recordingSender) *harness {
	t.Helper()

	pool := testsupport.Contact(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	module := contact.New(contact.Dependencies{
		Pool:          pool,
		Sender:        sender,
		Limiter:       security.NewLimiter(cache.NewNoop(), log),
		PerHour:       perHour,
		IPHashSecret:  []byte("contact-test-secret"),
		DefaultLocale: kernel.LocaleEnglish,
		Logger:        log,
	})

	wrap := func(handler http.Handler) *httptest.Server {
		server := httptest.NewServer(httpx.RequestID(httpx.WithLogger(log)(httpx.ClientIP(nil)(handler))))
		t.Cleanup(server.Close)
		return server
	}

	return &harness{
		t:      t,
		pool:   pool,
		public: wrap(module.PublicRoutes()),
		admin:  wrap(module.AdminRoutes()),
		module: module,
		sender: sender,
	}
}

func (h *harness) do(server *httptest.Server, method, path, body string) *http.Response {
	h.t.Helper()

	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}

	req, err := http.NewRequestWithContext(h.t.Context(), method, server.URL+path, reader)
	if err != nil {
		h.t.Fatalf("building request failed: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("%s %s failed: %v", method, path, err)
	}
	h.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func decode(t *testing.T, resp *http.Response, target any) {
	t.Helper()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading body failed: %v", err)
	}
	resp.Body = io.NopCloser(strings.NewReader(string(raw)))

	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decoding body %q failed: %v", string(raw), err)
	}
}

const validSubmission = `{
  "name": "Ada Lovelace",
  "email": "ada@example.com",
  "subject": "About the attendance case study",
  "message": "I read your write-up on the outbox pattern and had a question about ordering.",
  "locale": "en",
  "seconds_on_form": 40
}`

func TestValidSubmissionIsStoredAndQueued(t *testing.T) {
	h := newHarness(t, 10, &recordingSender{})

	resp := h.do(h.public, http.MethodPost, "/", validSubmission)
	if resp.StatusCode != http.StatusAccepted {
		var problem httpx.Problem
		decode(t, resp, &problem)
		t.Fatalf("submit = %d (%v), want 202", resp.StatusCode, problem.Errors)
	}

	var status, notification string
	err := h.pool.QueryRow(t.Context(),
		"SELECT status, notification_status FROM contact_messages WHERE email = 'ada@example.com'").
		Scan(&status, &notification)
	if err != nil {
		t.Fatalf("reading the stored message failed: %v", err)
	}
	if status != "unread" {
		t.Errorf("status = %q, want unread", status)
	}
	if notification != "pending" {
		t.Errorf("notification_status = %q, want pending", notification)
	}
}

func TestTheSubmitterIsNeverToldWhetherDeliveryWorked(t *testing.T) {
	sender := &recordingSender{failFor: 100}
	h := newHarness(t, 10, sender)

	resp := h.do(h.public, http.MethodPost, "/", validSubmission)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("submit = %d, want 202 even when email will fail", resp.StatusCode)
	}

	var stored int
	if err := h.pool.QueryRow(t.Context(), "SELECT count(*) FROM contact_messages").Scan(&stored); err != nil {
		t.Fatalf("counting messages failed: %v", err)
	}
	if stored != 1 {
		t.Errorf("stored messages = %d; persistence must not depend on delivery", stored)
	}
}

func TestNotificationIsDeliveredWithAReplyToHeader(t *testing.T) {
	sender := &recordingSender{}
	h := newHarness(t, 10, sender)

	h.do(h.public, http.MethodPost, "/", validSubmission)

	sent, err := h.module.Service.DeliverPending(t.Context())
	if err != nil {
		t.Fatalf("DeliverPending failed: %v", err)
	}
	if sent != 1 {
		t.Fatalf("delivered %d notifications, want 1", sent)
	}

	delivered := sender.delivered()
	if len(delivered) != 1 {
		t.Fatalf("sender received %d messages, want 1", len(delivered))
	}
	if delivered[0].ReplyTo != "ada@example.com" {
		t.Errorf("Reply-To = %q, want the sender's address", delivered[0].ReplyTo)
	}
	if !strings.Contains(delivered[0].Body, "outbox pattern") {
		t.Errorf("the notification body does not contain the message")
	}

	var status string
	if err := h.pool.QueryRow(t.Context(),
		"SELECT notification_status FROM contact_messages").Scan(&status); err != nil {
		t.Fatalf("reading notification status failed: %v", err)
	}
	if status != "sent" {
		t.Errorf("notification_status = %q, want sent", status)
	}
}

func TestFailedDeliveryIsRetriedWithBackoff(t *testing.T) {
	sender := &recordingSender{failFor: 1}
	h := newHarness(t, 10, sender)

	h.do(h.public, http.MethodPost, "/", validSubmission)

	if sent, _ := h.module.Service.DeliverPending(t.Context()); sent != 0 {
		t.Fatalf("the first attempt reported %d deliveries, want 0", sent)
	}

	var status string
	var attempts int
	var nextAttempt *string
	err := h.pool.QueryRow(t.Context(),
		`SELECT notification_status, notification_attempts, notification_next_attempt_at::text
		 FROM contact_messages`).Scan(&status, &attempts, &nextAttempt)
	if err != nil {
		t.Fatalf("reading retry state failed: %v", err)
	}
	if status != "pending" {
		t.Errorf("notification_status = %q, want pending so it retries", status)
	}
	if attempts != 1 {
		t.Errorf("attempts = %d, want 1", attempts)
	}
	if nextAttempt == nil {
		t.Error("no retry time was scheduled")
	}

	if _, err := h.pool.Exec(t.Context(),
		"UPDATE contact_messages SET notification_next_attempt_at = now() - interval '1 minute'"); err != nil {
		t.Fatalf("moving the retry time failed: %v", err)
	}

	sent, err := h.module.Service.DeliverPending(t.Context())
	if err != nil {
		t.Fatalf("DeliverPending failed: %v", err)
	}
	if sent != 1 {
		t.Errorf("the retry delivered %d, want 1", sent)
	}
}

func TestDeliveryGivesUpAfterTheAttemptLimit(t *testing.T) {
	sender := &recordingSender{failFor: 100}
	h := newHarness(t, 10, sender)

	h.do(h.public, http.MethodPost, "/", validSubmission)

	for range 6 {
		if _, err := h.module.Service.DeliverPending(t.Context()); err != nil {
			t.Fatalf("DeliverPending failed: %v", err)
		}
		if _, err := h.pool.Exec(t.Context(),
			"UPDATE contact_messages SET notification_next_attempt_at = now() - interval '1 minute'"); err != nil {
			t.Fatalf("moving the retry time failed: %v", err)
		}
	}

	var status string
	var attempts int
	err := h.pool.QueryRow(t.Context(),
		"SELECT notification_status, notification_attempts FROM contact_messages").Scan(&status, &attempts)
	if err != nil {
		t.Fatalf("reading notification state failed: %v", err)
	}
	if status != "failed" {
		t.Errorf("notification_status = %q, want failed after the attempt limit", status)
	}
	if attempts < 5 {
		t.Errorf("attempts = %d, want at least 5", attempts)
	}
}

func TestHoneypotSubmissionIsMarkedSpamAndNeverEmailed(t *testing.T) {
	sender := &recordingSender{}
	h := newHarness(t, 10, sender)

	body := `{"name":"Bot","email":"bot@example.com",
	  "message":"Buy cheap things at my site right now please","locale":"en",
	  "website":"http://spam.example","seconds_on_form":40}`

	if resp := h.do(h.public, http.MethodPost, "/", body); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("submit = %d, want 202 so the bot learns nothing", resp.StatusCode)
	}

	var status, notification string
	err := h.pool.QueryRow(t.Context(),
		"SELECT status, notification_status FROM contact_messages").Scan(&status, &notification)
	if err != nil {
		t.Fatalf("reading the stored message failed: %v", err)
	}
	if status != "spam" {
		t.Errorf("status = %q, want spam", status)
	}
	if notification != "skipped" {
		t.Errorf("notification_status = %q, want skipped", notification)
	}

	if _, err := h.module.Service.DeliverPending(t.Context()); err != nil {
		t.Fatalf("DeliverPending failed: %v", err)
	}
	if len(sender.delivered()) != 0 {
		t.Error("a spam submission triggered an email")
	}
}

func TestInstantSubmissionIsTreatedAsAutomated(t *testing.T) {
	h := newHarness(t, 10, &recordingSender{})

	body := `{"name":"Fast","email":"fast@example.com",
	  "message":"This message was typed impossibly quickly by a human being.","locale":"en",
	  "seconds_on_form":1}`

	h.do(h.public, http.MethodPost, "/", body)

	var status string
	if err := h.pool.QueryRow(t.Context(), "SELECT status FROM contact_messages").Scan(&status); err != nil {
		t.Fatalf("reading status failed: %v", err)
	}
	if status != "spam" {
		t.Errorf("status = %q, want spam for an instant submission", status)
	}
}

func TestValidationRejectsBadSubmissions(t *testing.T) {
	h := newHarness(t, 100, &recordingSender{})

	cases := map[string]string{
		"no name":       `{"name":"","email":"a@b.co","message":"A message long enough to pass."}`,
		"bad email":     `{"name":"A","email":"not-an-email","message":"A message long enough to pass."}`,
		"short message": `{"name":"A","email":"a@b.co","message":"too short"}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			resp := h.do(h.public, http.MethodPost, "/", body)
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, want 422", resp.StatusCode)
			}
		})
	}
}

func TestSubmissionsAreRateLimited(t *testing.T) {
	h := newHarness(t, 2, &recordingSender{})

	for attempt := 1; attempt <= 2; attempt++ {
		body := strings.Replace(validSubmission, "ada@example.com",
			"ada"+string(rune('0'+attempt))+"@example.com", 1)
		if resp := h.do(h.public, http.MethodPost, "/", body); resp.StatusCode != http.StatusAccepted {
			t.Fatalf("attempt %d = %d, want 202", attempt, resp.StatusCode)
		}
	}

	resp := h.do(h.public, http.MethodPost, "/", validSubmission)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("the third submission = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Error("the rate limited response carries no Retry-After header")
	}
}

func TestTheRawClientAddressIsNeverStored(t *testing.T) {
	h := newHarness(t, 10, &recordingSender{})

	h.do(h.public, http.MethodPost, "/", validSubmission)

	var ipHash []byte
	if err := h.pool.QueryRow(t.Context(), "SELECT ip_hash FROM contact_messages").Scan(&ipHash); err != nil {
		t.Fatalf("reading ip_hash failed: %v", err)
	}
	if len(ipHash) == 0 {
		t.Fatal("no client fingerprint was recorded")
	}
	if strings.Contains(string(ipHash), "127.0.0.1") {
		t.Error("the raw client address was stored")
	}
	if len(ipHash) != 16 {
		t.Errorf("ip_hash is %d bytes, want a 16-byte digest", len(ipHash))
	}
}

func TestAdminCanReadAndArchiveMessages(t *testing.T) {
	h := newHarness(t, 10, &recordingSender{})
	h.do(h.public, http.MethodPost, "/", validSubmission)

	listing := h.do(h.admin, http.MethodGet, "/?status=unread", "")
	var page struct {
		Data []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Email  string `json:"email"`
		} `json:"data"`
		Meta httpx.Meta `json:"meta"`
	}
	decode(t, listing, &page)

	if len(page.Data) != 1 {
		t.Fatalf("unread listing returned %d messages, want 1", len(page.Data))
	}
	id := page.Data[0].ID

	read := h.do(h.admin, http.MethodPatch, "/"+id, `{"status":"read"}`)
	if read.StatusCode != http.StatusOK {
		t.Fatalf("marking as read = %d, want 200", read.StatusCode)
	}

	archived := h.do(h.admin, http.MethodPatch, "/"+id, `{"status":"archived"}`)
	if archived.StatusCode != http.StatusOK {
		t.Fatalf("archiving = %d, want 200", archived.StatusCode)
	}

	var status string
	var readAt, archivedAt *string
	err := h.pool.QueryRow(t.Context(),
		"SELECT status, read_at::text, archived_at::text FROM contact_messages").
		Scan(&status, &readAt, &archivedAt)
	if err != nil {
		t.Fatalf("reading final state failed: %v", err)
	}
	if status != "archived" {
		t.Errorf("status = %q, want archived", status)
	}
	if readAt == nil {
		t.Error("read_at was not stamped")
	}
	if archivedAt == nil {
		t.Error("archived_at was not stamped")
	}

	unread, err := h.module.Service.CountUnread(t.Context())
	if err != nil {
		t.Fatalf("CountUnread failed: %v", err)
	}
	if unread != 0 {
		t.Errorf("unread count = %d, want 0", unread)
	}
}

func TestAdminSearchFindsMessages(t *testing.T) {
	h := newHarness(t, 10, &recordingSender{})
	h.do(h.public, http.MethodPost, "/", validSubmission)

	found := h.do(h.admin, http.MethodGet, "/?q=outbox", "")
	var page struct {
		Data []json.RawMessage `json:"data"`
	}
	decode(t, found, &page)
	if len(page.Data) != 1 {
		t.Errorf("search for a body term returned %d messages, want 1", len(page.Data))
	}

	missing := h.do(h.admin, http.MethodGet, "/?q=nonexistentterm", "")
	var empty struct {
		Data []json.RawMessage `json:"data"`
	}
	decode(t, missing, &empty)
	if len(empty.Data) != 0 {
		t.Errorf("search for an absent term returned %d messages, want 0", len(empty.Data))
	}
}

func TestDeliveryIsSkippedWhenNoRecipientIsConfigured(t *testing.T) {
	sender := &recordingSender{disabled: true}
	h := newHarness(t, 10, sender)

	h.do(h.public, http.MethodPost, "/", validSubmission)

	var notification string
	if err := h.pool.QueryRow(t.Context(),
		"SELECT notification_status FROM contact_messages").Scan(&notification); err != nil {
		t.Fatalf("reading notification status failed: %v", err)
	}
	if notification != "skipped" {
		t.Errorf("notification_status = %q, want skipped when no recipient is configured", notification)
	}
}
