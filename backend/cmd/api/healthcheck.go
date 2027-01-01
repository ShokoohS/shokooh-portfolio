package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

const (
	probeHost        = "127.0.0.1"
	defaultProbePort = 8080
)

func probePort() (int, error) {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		return defaultProbePort, nil
	}

	_, rawPort, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, fmt.Errorf("parse HTTP_ADDR %q: %w", addr, err)
	}

	port, err := strconv.Atoi(rawPort)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("HTTP_ADDR %q does not contain a valid port", addr)
	}
	return port, nil
}

func probeReadiness(ctx context.Context) error {
	port, err := probePort()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	url := "http://" + probeHost + ":" + strconv.Itoa(port) + "/ready"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("build readiness request: %w", err)
	}

	client := &http.Client{
		Timeout: 4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("probe %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readiness probe returned %d", resp.StatusCode)
	}
	return nil
}
