package media_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/storage"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
)

type harness struct {
	t      *testing.T
	pool   *pgxpool.Pool
	admin  *httptest.Server
	resume *httptest.Server
	public *httptest.Server
	store  storage.Store
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT is not set; skipping media integration tests")
	}

	pool := testsupport.Media(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	storageConfig := config.Storage{
		Endpoint:         endpoint,
		Region:           "us-east-1",
		Bucket:           "portfolio-media-test",
		AccessKeyID:      envOr("TEST_S3_ACCESS_KEY_ID", "portfolio-local-access-key"),
		SecretAccessKey:  envOr("TEST_S3_SECRET_ACCESS_KEY", "portfolio-local-secret-key"),
		UsePathStyle:     true,
		PublicBaseURL:    endpoint + "/portfolio-media-test",
		UploadMaxBytes:   1 << 20,
		AllowedMIMETypes: []string{"image/png", "image/jpeg", "application/pdf"},
		AutoCreateBucket: true,
	}

	store, err := storage.NewS3(t.Context(), storageConfig, log)
	if err != nil {
		t.Fatalf("connecting to object storage failed: %v", err)
	}

	module := media.New(media.Dependencies{
		Pool:          pool,
		Store:         store,
		Config:        storageConfig,
		DefaultLocale: kernel.LocaleEnglish,
		Logger:        log,
	})

	wrap := func(handler http.Handler) *httptest.Server {
		server := httptest.NewServer(httpx.RequestID(httpx.WithLogger(log)(handler)))
		t.Cleanup(server.Close)
		return server
	}

	return &harness{
		t:      t,
		pool:   pool,
		admin:  wrap(module.AdminRoutes()),
		resume: wrap(module.AdminResumeRoutes()),
		public: wrap(module.PublicResumeRoutes()),
		store:  store,
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func (h *harness) uploadFile(filename, declaredType string, payload []byte) *http.Response {
	h.t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition",
		mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": filename}))
	if declaredType != "" {
		header.Set("Content-Type", declaredType)
	}

	part, err := writer.CreatePart(header)
	if err != nil {
		h.t.Fatalf("building multipart form failed: %v", err)
	}
	if _, err := part.Write(payload); err != nil {
		h.t.Fatalf("writing multipart body failed: %v", err)
	}
	if err := writer.Close(); err != nil {
		h.t.Fatalf("closing multipart writer failed: %v", err)
	}

	req, err := http.NewRequestWithContext(h.t.Context(), http.MethodPost, h.admin.URL+"/upload", &body)
	if err != nil {
		h.t.Fatalf("building request failed: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("upload failed: %v", err)
	}
	h.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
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
	resp.Body = io.NopCloser(bytes.NewReader(raw))

	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decoding body %q failed: %v", string(raw), err)
	}
}

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})

	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatalf("encoding png failed: %v", err)
	}
	return buffer.Bytes()
}

func pdfBytes() []byte {
	return []byte("%PDF-1.7\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n")
}

type assetResponse struct {
	Data struct {
		ID               string            `json:"id"`
		URL              string            `json:"url"`
		StorageKey       string            `json:"storage_key"`
		OriginalFilename string            `json:"original_filename"`
		MIMEType         string            `json:"mime_type"`
		SizeBytes        int64             `json:"size_bytes"`
		Width            *int              `json:"width"`
		Height           *int              `json:"height"`
		Kind             string            `json:"kind"`
		Checksum         string            `json:"checksum_sha256"`
		AltText          map[string]string `json:"alt_text"`
	} `json:"data"`
}

func TestUploadingAnImageStoresItAndRecordsDimensions(t *testing.T) {
	h := newHarness(t)

	resp := h.uploadFile("Screen Shot.png", "image/png", pngBytes(t, 40, 25))
	if resp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(t, resp, &problem)
		t.Fatalf("upload = %d (%v), want 201", resp.StatusCode, problem.Errors)
	}

	var payload assetResponse
	decode(t, resp, &payload)

	if payload.Data.MIMEType != "image/png" {
		t.Errorf("mime_type = %q, want image/png", payload.Data.MIMEType)
	}
	if payload.Data.Kind != "image" {
		t.Errorf("kind = %q, want image", payload.Data.Kind)
	}
	if payload.Data.Width == nil || *payload.Data.Width != 40 {
		t.Errorf("width = %v, want 40", payload.Data.Width)
	}
	if payload.Data.Height == nil || *payload.Data.Height != 25 {
		t.Errorf("height = %v, want 25", payload.Data.Height)
	}
	if payload.Data.URL == "" {
		t.Error("the response carries no public URL")
	}

	present, err := h.store.Exists(t.Context(), payload.Data.StorageKey)
	if err != nil {
		t.Fatalf("checking object storage failed: %v", err)
	}
	if !present {
		t.Error("the object is not present in storage after a successful upload")
	}
}

func TestStorageKeyDoesNotLeakTheOriginalPath(t *testing.T) {
	h := newHarness(t)

	resp := h.uploadFile(`..\..\windows\system32\evil.png`, "image/png", pngBytes(t, 4, 4))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload = %d, want 201", resp.StatusCode)
	}

	var payload assetResponse
	decode(t, resp, &payload)

	if strings.Contains(payload.Data.StorageKey, "..") {
		t.Errorf("storage key %q contains a traversal sequence", payload.Data.StorageKey)
	}
	if strings.Contains(payload.Data.OriginalFilename, "\\") ||
		strings.Contains(payload.Data.OriginalFilename, "/") {
		t.Errorf("original filename %q retains path separators", payload.Data.OriginalFilename)
	}
}

func TestContentIsSniffedRatherThanTrusted(t *testing.T) {
	h := newHarness(t)

	script := []byte("<?php system($_GET['cmd']); ?>")
	resp := h.uploadFile("innocent.png", "image/png", script)

	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("a PHP payload disguised as a PNG returned %d, want 422", resp.StatusCode)
	}

	var problem httpx.Problem
	decode(t, resp, &problem)
	if len(problem.Errors) == 0 {
		t.Error("the rejection carries no explanation")
	}
}

func TestDeclaredTypeMustMatchTheContent(t *testing.T) {
	h := newHarness(t)

	resp := h.uploadFile("document.pdf", "application/pdf", pngBytes(t, 4, 4))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a PNG declared as a PDF returned %d, want 422", resp.StatusCode)
	}
}

func TestDisallowedTypeIsRejected(t *testing.T) {
	h := newHarness(t)

	gif := append([]byte("GIF89a"), make([]byte, 32)...)
	resp := h.uploadFile("animation.gif", "image/gif", gif)

	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a GIF outside the allow-list returned %d, want 422", resp.StatusCode)
	}
}

func TestEmptyUploadIsRejected(t *testing.T) {
	h := newHarness(t)

	resp := h.uploadFile("empty.png", "image/png", nil)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an empty upload returned %d, want 422", resp.StatusCode)
	}
}

func TestOversizedUploadIsRejected(t *testing.T) {
	h := newHarness(t)

	oversized := pngBytes(t, 900, 900)
	if len(oversized) <= 1<<20 {
		oversized = append(oversized, make([]byte, 1<<20)...)
	}

	resp := h.uploadFile("huge.png", "image/png", oversized)
	if resp.StatusCode != http.StatusUnprocessableEntity &&
		resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("an oversized upload returned %d, want 422 or 413", resp.StatusCode)
	}
}

func TestIdenticalContentIsStoredOnce(t *testing.T) {
	h := newHarness(t)
	payload := pngBytes(t, 12, 12)

	first := h.uploadFile("one.png", "image/png", payload)
	second := h.uploadFile("two.png", "image/png", payload)

	var a, b assetResponse
	decode(t, first, &a)
	decode(t, second, &b)

	if a.Data.ID != b.Data.ID {
		t.Errorf("identical content produced two assets: %s and %s", a.Data.ID, b.Data.ID)
	}

	var stored int
	if err := h.pool.QueryRow(t.Context(), "SELECT count(*) FROM media_assets").Scan(&stored); err != nil {
		t.Fatalf("counting assets failed: %v", err)
	}
	if stored != 1 {
		t.Errorf("media_assets holds %d rows, want 1", stored)
	}
}

func TestAlternativeTextIsStoredPerLocale(t *testing.T) {
	h := newHarness(t)

	upload := h.uploadFile("diagram.png", "image/png", pngBytes(t, 8, 8))
	var created assetResponse
	decode(t, upload, &created)

	body := `{"translations":{"en":{"alt_text":"An architecture diagram","caption":"Figure 1"},` +
		`"fa":{"alt_text":"نمودار معماری","caption":"شکل ۱"}}}`

	resp := h.do(h.admin, http.MethodPatch, "/"+created.Data.ID, body)
	if resp.StatusCode != http.StatusOK {
		var problem httpx.Problem
		decode(t, resp, &problem)
		t.Fatalf("patch = %d (%v), want 200", resp.StatusCode, problem.Errors)
	}

	var updated assetResponse
	decode(t, resp, &updated)

	if updated.Data.AltText["en"] != "An architecture diagram" {
		t.Errorf("english alt text = %q", updated.Data.AltText["en"])
	}
	if updated.Data.AltText["fa"] != "نمودار معماری" {
		t.Errorf("persian alt text = %q", updated.Data.AltText["fa"])
	}
}

func TestDeletingAnAssetRemovesTheObject(t *testing.T) {
	h := newHarness(t)

	upload := h.uploadFile("temporary.png", "image/png", pngBytes(t, 6, 6))
	var created assetResponse
	decode(t, upload, &created)

	if resp := h.do(h.admin, http.MethodDelete, "/"+created.Data.ID, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}

	present, err := h.store.Exists(t.Context(), created.Data.StorageKey)
	if err != nil {
		t.Fatalf("checking object storage failed: %v", err)
	}
	if present {
		t.Error("the object remains in storage after the record was deleted")
	}

	if repeat := h.do(h.admin, http.MethodDelete, "/"+created.Data.ID, ""); repeat.StatusCode != http.StatusNotFound {
		t.Errorf("deleting twice = %d, want 404", repeat.StatusCode)
	}
}

func TestResumeMustBeAPdf(t *testing.T) {
	h := newHarness(t)

	upload := h.uploadFile("not-a-resume.png", "image/png", pngBytes(t, 5, 5))
	var created assetResponse
	decode(t, upload, &created)

	resp := h.do(h.resume, http.MethodPost, "/", `{"media_id":"`+created.Data.ID+`","locale":"en"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("publishing an image as a resume = %d, want 422", resp.StatusCode)
	}
}

func TestResumeIsPublishedVersionedAndDownloadable(t *testing.T) {
	h := newHarness(t)

	first := h.uploadFile("resume-v1.pdf", "application/pdf", pdfBytes())
	var createdFirst assetResponse
	decode(t, first, &createdFirst)

	publish := h.do(h.resume, http.MethodPost, "/",
		`{"media_id":"`+createdFirst.Data.ID+`","locale":"en"}`)
	if publish.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(t, publish, &problem)
		t.Fatalf("publishing a resume = %d (%v), want 201", publish.StatusCode, problem.Errors)
	}

	download := h.do(h.public, http.MethodGet, "/?locale=en", "")
	if download.StatusCode != http.StatusOK {
		t.Fatalf("downloading the resume = %d, want 200", download.StatusCode)
	}
	if got := download.Header.Get("Content-Type"); got != "application/pdf" {
		t.Errorf("content type = %q, want application/pdf", got)
	}
	if got := download.Header.Get("Content-Disposition"); !strings.Contains(got, "resume-v1.pdf") {
		t.Errorf("content disposition = %q, want the original filename", got)
	}
	if got := download.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}

	body, err := io.ReadAll(download.Body)
	if err != nil {
		t.Fatalf("reading the resume failed: %v", err)
	}
	if !bytes.HasPrefix(body, []byte("%PDF-")) {
		t.Error("the downloaded bytes are not a PDF")
	}

	second := h.uploadFile("resume-v2.pdf", "application/pdf", append(pdfBytes(), '\n'))
	var createdSecond assetResponse
	decode(t, second, &createdSecond)

	republish := h.do(h.resume, http.MethodPost, "/",
		`{"media_id":"`+createdSecond.Data.ID+`","locale":"en"}`)
	if republish.StatusCode != http.StatusCreated {
		t.Fatalf("republishing = %d, want 201", republish.StatusCode)
	}

	var current int
	err = h.pool.QueryRow(t.Context(),
		"SELECT count(*) FROM resume_files WHERE locale = 'en' AND is_current").Scan(&current)
	if err != nil {
		t.Fatalf("counting current resumes failed: %v", err)
	}
	if current != 1 {
		t.Errorf("%d resumes are marked current for one locale, want exactly 1", current)
	}

	var versions int
	if err := h.pool.QueryRow(t.Context(),
		"SELECT count(*) FROM resume_files WHERE locale = 'en'").Scan(&versions); err != nil {
		t.Fatalf("counting resume versions failed: %v", err)
	}
	if versions != 2 {
		t.Errorf("resume versions = %d, want 2; the previous version must be retained", versions)
	}

	latest := h.do(h.public, http.MethodGet, "/?locale=en", "")
	if got := latest.Header.Get("Content-Disposition"); !strings.Contains(got, "resume-v2.pdf") {
		t.Errorf("the download still serves the old version: %q", got)
	}
}

func TestMissingResumeReturnsNotFound(t *testing.T) {
	h := newHarness(t)

	resp := h.do(h.public, http.MethodGet, "/?locale=fa", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("downloading an unpublished resume = %d, want 404", resp.StatusCode)
	}
}
