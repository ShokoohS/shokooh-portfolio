package httpx

import (
	"encoding/json"
	"log/slog"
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
