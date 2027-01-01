package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/media/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/storage"
)

const (
	signedURLTTL = 15 * time.Minute

	PublicMediaPath = "/api/v1/media/"
)

type AssetView struct {
	ID               uuid.UUID         `json:"id"`
	URL              string            `json:"url"`
	StorageKey       string            `json:"storage_key"`
	OriginalFilename string            `json:"original_filename"`
	MIMEType         string            `json:"mime_type"`
	SizeBytes        int64             `json:"size_bytes"`
	Width            *int              `json:"width,omitempty"`
	Height           *int              `json:"height,omitempty"`
	Kind             string            `json:"kind"`
	Checksum         string            `json:"checksum_sha256"`
	AltText          map[string]string `json:"alt_text"`
	Caption          map[string]string `json:"caption"`
	CreatedAt        time.Time         `json:"created_at"`
}

type ResumeView struct {
	ID        uuid.UUID `json:"id"`
	Locale    string    `json:"locale"`
	Version   int       `json:"version"`
	IsCurrent bool      `json:"is_current"`
	Asset     AssetView `json:"asset"`
	CreatedAt time.Time `json:"created_at"`
}

type Repository interface {
	Create(ctx context.Context, asset domain.Asset) (domain.Asset, error)
	ByID(ctx context.Context, id uuid.UUID) (domain.Asset, error)
	ByChecksum(ctx context.Context, checksum []byte) (domain.Asset, error)
	List(ctx context.Context, kind *string, limit, offset int32) ([]domain.Asset, int64, error)
	Delete(ctx context.Context, id uuid.UUID) error
	ReplaceTranslations(ctx context.Context, id uuid.UUID, translations []domain.Translation) error
	PublishResume(ctx context.Context, assetID uuid.UUID, locale kernel.Locale) (ResumeView, error)
	CurrentResume(ctx context.Context, locale kernel.Locale) (ResumeView, error)
	ListResumes(ctx context.Context) ([]ResumeView, error)
}

type Config struct {
	Bucket           string
	MaxUploadBytes   int64
	AllowedMIMETypes []string
}

type Service struct {
	repository Repository
	store      storage.Store
	cfg        Config
	log        *slog.Logger
}

func NewService(repository Repository, store storage.Store, cfg Config, log *slog.Logger) *Service {
	return &Service{repository: repository, store: store, cfg: cfg, log: log}
}

type UploadCommand struct {
	Filename    string
	ContentType string
	Body        io.Reader
	UploadedBy  *uuid.UUID
	Kind        *domain.Kind
}

func (s *Service) Upload(ctx context.Context, cmd UploadCommand) (AssetView, error) {
	payload, err := s.readBounded(cmd.Body)
	if err != nil {
		return AssetView{}, err
	}

	head := payload
	if len(head) > domain.SniffLength {
		head = head[:domain.SniffLength]
	}

	mimeType, extension, err := domain.VerifyContentType(head, cmd.ContentType, s.cfg.AllowedMIMETypes)
	if err != nil {
		return AssetView{}, err
	}

	checksum := sha256.Sum256(payload)

	if existing, err := s.repository.ByChecksum(ctx, checksum[:]); err == nil {
		return s.toView(existing), nil
	} else if !errors.Is(err, kernel.ErrNotFound) {
		return AssetView{}, fmt.Errorf("look up existing asset: %w", err)
	}

	kind := domain.KindForMIME(mimeType)
	if cmd.Kind != nil {
		kind = *cmd.Kind
	}

	asset := domain.Asset{
		ID:               uuid.Must(uuid.NewV7()),
		Bucket:           s.cfg.Bucket,
		OriginalFilename: domain.SafeFilename(cmd.Filename),
		MIMEType:         mimeType,
		SizeBytes:        int64(len(payload)),
		ChecksumSHA256:   checksum[:],
		Kind:             kind,
		UploadedBy:       cmd.UploadedBy,
	}
	asset.StorageKey = storageKey(asset.ID, asset.OriginalFilename, extension)

	if width, height, ok := imageDimensions(payload); ok {
		asset.Width = &width
		asset.Height = &height
	}

	if err := asset.Validate(); err != nil {
		return AssetView{}, err
	}

	if err := s.store.Put(ctx, storage.PutRequest{
		Key:          asset.StorageKey,
		ContentType:  asset.MIMEType,
		Size:         asset.SizeBytes,
		Body:         bytes.NewReader(payload),
		CacheControl: "public, max-age=31536000, immutable",
	}); err != nil {
		return AssetView{}, fmt.Errorf("store upload: %w", err)
	}

	stored, err := s.repository.Create(ctx, asset)
	if err != nil {
		if deleteErr := s.store.Delete(ctx, asset.StorageKey); deleteErr != nil {
			s.log.Error("orphaned object left in storage after a failed insert",
				slog.String("key", asset.StorageKey),
				slog.String("error", deleteErr.Error()))
		}
		return AssetView{}, fmt.Errorf("record upload: %w", err)
	}

	return s.toView(stored), nil
}

func (s *Service) readBounded(body io.Reader) ([]byte, error) {
	limited := io.LimitReader(body, s.cfg.MaxUploadBytes+1)

	payload, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read upload: %w", err)
	}

	if int64(len(payload)) > s.cfg.MaxUploadBytes {
		return nil, kernel.ValidationError{
			Field:   "file",
			Code:    "too_large",
			Message: fmt.Sprintf("the file exceeds the %d byte limit", s.cfg.MaxUploadBytes),
		}
	}
	if len(payload) == 0 {
		return nil, kernel.ValidationError{Field: "file", Code: "empty", Message: "the file is empty"}
	}
	return payload, nil
}

func (s *Service) List(ctx context.Context, kind *string, page, perPage int) ([]AssetView, int64, error) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > 100 {
		perPage = 24
	}

	assets, total, err := s.repository.List(ctx, kind,
		kernel.ToInt32(perPage), kernel.ToInt32((page-1)*perPage))
	if err != nil {
		return nil, 0, fmt.Errorf("list media: %w", err)
	}

	views := make([]AssetView, 0, len(assets))
	for i := range assets {
		views = append(views, s.toView(assets[i]))
	}
	return views, total, nil
}

func (s *Service) ByID(ctx context.Context, id uuid.UUID) (AssetView, error) {
	asset, err := s.repository.ByID(ctx, id)
	if err != nil {
		return AssetView{}, err
	}
	return s.toView(asset), nil
}

func (s *Service) UpdateMetadata(ctx context.Context, id uuid.UUID, translations []domain.Translation) (AssetView, error) {
	asset, err := s.repository.ByID(ctx, id)
	if err != nil {
		return AssetView{}, err
	}

	asset.Translations = translations
	if err := asset.Validate(); err != nil {
		return AssetView{}, err
	}

	if err := s.repository.ReplaceTranslations(ctx, id, translations); err != nil {
		return AssetView{}, fmt.Errorf("update media metadata: %w", err)
	}

	updated, err := s.repository.ByID(ctx, id)
	if err != nil {
		return AssetView{}, err
	}
	return s.toView(updated), nil
}

func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	asset, err := s.repository.ByID(ctx, id)
	if err != nil {
		return err
	}

	if err := s.repository.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete media record: %w", err)
	}

	if err := s.store.Delete(ctx, asset.StorageKey); err != nil {
		s.log.Error("media record deleted but the object remains in storage",
			slog.String("key", asset.StorageKey),
			slog.String("error", err.Error()))
	}
	return nil
}

func (s *Service) PublishResume(ctx context.Context, assetID uuid.UUID, locale kernel.Locale) (ResumeView, error) {
	asset, err := s.repository.ByID(ctx, assetID)
	if err != nil {
		return ResumeView{}, err
	}

	if asset.MIMEType != "application/pdf" {
		var problems kernel.ValidationErrors
		problems.Add("media_id", "not_a_pdf", "a resume must be a PDF")
		return ResumeView{}, problems
	}

	resume, err := s.repository.PublishResume(ctx, assetID, locale)
	if err != nil {
		return ResumeView{}, fmt.Errorf("publish resume: %w", err)
	}
	resume.Asset = s.decorate(resume.Asset)
	return resume, nil
}

func (s *Service) CurrentResume(ctx context.Context, locale kernel.Locale) (ResumeView, error) {
	resume, err := s.repository.CurrentResume(ctx, locale)
	if err != nil {
		return ResumeView{}, err
	}
	resume.Asset = s.decorate(resume.Asset)
	return resume, nil
}

func (s *Service) ListResumes(ctx context.Context) ([]ResumeView, error) {
	resumes, err := s.repository.ListResumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list resumes: %w", err)
	}
	for i := range resumes {
		resumes[i].Asset = s.decorate(resumes[i].Asset)
	}
	return resumes, nil
}

func (s *Service) Open(ctx context.Context, key string) (storage.Object, error) {
	return s.store.Get(ctx, key)
}

func (s *Service) SignedURL(ctx context.Context, key string) (string, error) {
	return s.store.SignedURL(ctx, key, signedURLTTL)
}

func (s *Service) Ping(ctx context.Context) error { return s.store.Ping(ctx) }

func (s *Service) toView(asset domain.Asset) AssetView {
	view := AssetView{
		ID:               asset.ID,
		StorageKey:       asset.StorageKey,
		OriginalFilename: asset.OriginalFilename,
		MIMEType:         asset.MIMEType,
		SizeBytes:        asset.SizeBytes,
		Width:            asset.Width,
		Height:           asset.Height,
		Kind:             asset.Kind.String(),
		Checksum:         hex.EncodeToString(asset.ChecksumSHA256),
		AltText:          map[string]string{},
		Caption:          map[string]string{},
		CreatedAt:        asset.CreatedAt,
	}

	for _, translation := range asset.Translations {
		view.AltText[translation.Locale.String()] = translation.AltText
		view.Caption[translation.Locale.String()] = translation.Caption
	}

	return s.decorate(view)
}

func (s *Service) decorate(view AssetView) AssetView {
	if direct := s.store.PublicURL(view.StorageKey); direct != "" {
		view.URL = direct
		return view
	}
	view.URL = PublicMediaPath + view.ID.String()
	return view
}

func storageKey(id uuid.UUID, filename, extension string) string {
	stem := strings.TrimSuffix(filename, path.Ext(filename))
	if stem == "" {
		stem = "file"
	}

	slug, err := kernel.NewSlug(strings.ReplaceAll(stem, " ", "-"))
	name := "file"
	if err == nil {
		name = slug.String()
	}

	identifier := id.String()
	return "media/" + identifier[:2] + "/" + identifier + "-" + name + extension
}

func imageDimensions(payload []byte) (width, height int, ok bool) {
	config, _, err := image.DecodeConfig(bytes.NewReader(payload))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return 0, 0, false
	}
	return config.Width, config.Height, true
}
