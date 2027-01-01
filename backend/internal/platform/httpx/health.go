package httpx

import (
	"context"
	"net/http"
	"time"
)

type Pinger interface {
	Ping(ctx context.Context) error
}

type dependency struct {
	name     string
	pinger   Pinger
	critical bool
}

type Health struct {
	version      string
	startedAt    time.Time
	dependencies []dependency
	timeout      time.Duration
}

func NewHealth(version string) *Health {
	return &Health{version: version, startedAt: time.Now(), timeout: 2 * time.Second}
}

func (h *Health) Require(name string, p Pinger) *Health {
	h.dependencies = append(h.dependencies, dependency{name: name, pinger: p, critical: true})
	return h
}

func (h *Health) Optional(name string, p Pinger) *Health {
	h.dependencies = append(h.dependencies, dependency{name: name, pinger: p, critical: false})
	return h
}

type componentStatus struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type healthReport struct {
	Status     string                     `json:"status"`
	Version    string                     `json:"version"`
	UptimeSecs int64                      `json:"uptime_seconds"`
	Components map[string]componentStatus `json:"components,omitempty"`
}

func (h *Health) Live(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, r, http.StatusOK, healthReport{
		Status:     "ok",
		Version:    h.version,
		UptimeSecs: int64(time.Since(h.startedAt).Seconds()),
	})
}

func (h *Health) Ready(w http.ResponseWriter, r *http.Request) {
	report, ready := h.probe(r.Context())

	status := http.StatusOK
	if !ready {
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, r, status, report)
}

func (h *Health) probe(ctx context.Context) (healthReport, bool) {
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()

	report := healthReport{
		Status:     "ok",
		Version:    h.version,
		UptimeSecs: int64(time.Since(h.startedAt).Seconds()),
		Components: make(map[string]componentStatus, len(h.dependencies)),
	}
	ready := true

	for _, dep := range h.dependencies {
		err := dep.pinger.Ping(ctx)
		switch {
		case err == nil:
			report.Components[dep.name] = componentStatus{Status: "ok"}
		case dep.critical:
			report.Components[dep.name] = componentStatus{Status: "down", Error: err.Error()}
			report.Status = "unavailable"
			ready = false
		default:
			report.Components[dep.name] = componentStatus{Status: "degraded", Error: err.Error()}
			if report.Status == "ok" {
				report.Status = "degraded"
			}
		}
	}

	return report, ready
}
