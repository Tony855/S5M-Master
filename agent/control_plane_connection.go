package main

import (
	mathrand "math/rand"
	"context"
	"io"
	"net/url"
	"strings"
	"fmt"
	"net/http"
	"time"
)

// Control-plane connectivity probes and reconnect backoff policy.
func probeControllerHTTP(cfg Config) error {
	base, err := url.Parse(strings.TrimRight(cfg.CentralURL, "/"))
	if err != nil || base.Host == "" {
		return fmt.Errorf("主控地址无效")
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/api/v1/health"
	base.RawPath = ""
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base.String(), nil)
	if err != nil {
		return err
	}
	resp, err := newAgentHTTPClient(5 * time.Second).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	// Even a 4xx/5xx response proves that the controller host is reachable.
	return nil
}

func nextReconnectDelay(current time.Duration) time.Duration {
	if current < 2*time.Second {
		return 2 * time.Second
	}
	current *= 2
	if current > 60*time.Second {
		return 60 * time.Second
	}
	return current
}

func reconnectDelayWithJitter(current time.Duration) time.Duration {
	base := current
	if base < 2*time.Second {
		base = 2 * time.Second
	}
	if base > 60*time.Second {
		base = 60 * time.Second
	}
	jitterMax := int64(base / 2)
	if jitterMax <= 0 {
		return base
	}
	return base + time.Duration(mathrand.Int63n(jitterMax))
}

