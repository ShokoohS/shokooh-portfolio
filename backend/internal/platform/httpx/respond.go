package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
)

type Meta struct {
	Page       int   `json:"page"`
	PerPage    int   `json:"per_page"`
	Total      int64 `json:"total"`
	TotalPages int   `json:"total_pages"`
}

type Envelope struct {
	Data any   `json:"data"`
	Meta *Meta `json:"meta,omitempty"`
}

func WriteJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	if payload == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		LoggerFrom(r.Context()).Error("writing json response failed",
			slog.String("error", err.Error()),
			slog.String("path", r.URL.Path))
	}
}

func WriteData(w http.ResponseWriter, r *http.Request, status int, data any) {
	WriteJSON(w, r, status, Envelope{Data: data})
}

func WritePage(w http.ResponseWriter, r *http.Request, data any, meta Meta) {
	WriteJSON(w, r, http.StatusOK, Envelope{Data: data, Meta: &meta})
}

func NoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

func itoa(v int) string { return strconv.Itoa(v) }

const maxRequestBodyBytes = 1 << 20

func DecodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	if contentType := r.Header.Get("Content-Type"); contentType != "" {
		media, _, err := mime.ParseMediaType(contentType)
		if err != nil || media != "application/json" {
			return errUnsupportedMediaType
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%w: %s", errMalformedJSON, err.Error())
	}
	if decoder.More() {
		return errTrailingContent
	}
	return nil
}

var (
	errMalformedJSON        = errors.New("the request body is not valid JSON")
	errTrailingContent      = errors.New("the request body contains more than one JSON value")
	errUnsupportedMediaType = errors.New("the request body must be application/json")
)

func WriteDecodeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errUnsupportedMediaType) {
		p := NewProblem("unsupported-media-type", "Unsupported media type", http.StatusUnsupportedMediaType)
		p.Detail = err.Error()
		WriteProblem(w, r, p)
		return
	}
	BadRequest(w, r, err.Error())
}
