// Package probe виконує рівно один HTTP/HTTPS GET на перевірку через стандартний
// net/http (REQ-F-007, REQ-F-008, REQ-NF-004, REQ-NF-008; RISK-002, RISK-005,
// RISK-006, RISK-011).
package probe

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Roma363/gouptime-pis/internal/domain"
	"github.com/Roma363/gouptime-pis/internal/logger"
)

// Prober — контракт однієї перевірки ресурсу.
type Prober interface {
	Check(ctx context.Context, r domain.Resource) domain.CheckResult
}

// Option налаштовує HTTPProber.
type Option func(*HTTPProber)

// WithTransport задає власний http.RoundTripper (наприклад, для довіри
// до сертифіката httptest.NewTLSServer).
func WithTransport(rt http.RoundTripper) Option {
	return func(p *HTTPProber) {
		if rt != nil {
			p.transport = rt
		}
	}
}

// WithLogger задає системний логер (події probe.start / probe.redirect / probe.completed).
func WithLogger(l *slog.Logger) Option {
	return func(p *HTTPProber) {
		if l != nil {
			p.log = l
		}
	}
}

// HTTPProber — реалізація Prober на net/http.
type HTTPProber struct {
	transport http.RoundTripper
	log       *slog.Logger
}

// New створює HTTPProber.
func New(opts ...Option) *HTTPProber {
	p := &HTTPProber{transport: http.DefaultTransport, log: logger.Nop()}
	for _, o := range opts {
		o(p)
	}
	return p
}

// Check виконує HTTP GET із тайм-аутом r.TimeoutMs, слідує максимум за
// domain.MaxRedirects редиректами та повертає класифікований CheckResult.
func (p *HTTPProber) Check(ctx context.Context, r domain.Resource) domain.CheckResult {
	logger.Event(p.log, slog.LevelInfo, logger.ComponentProbe, logger.EventProbeStart,
		"id", r.ID, "url", r.URL, "timeout_ms", r.TimeoutMs)

	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(r.TimeoutMs)*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, r.URL, nil)
	if err != nil {
		return p.finish(r, 0, 0, err)
	}

	visited := map[string]struct{}{
		r.URL:            {},
		req.URL.String(): {},
	}
	client := &http.Client{
		Transport: p.transport,
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) > domain.MaxRedirects {
				logger.Event(p.log, slog.LevelWarn, logger.ComponentProbe, logger.EventProbeRedirect,
					"id", r.ID, "redirect_count", len(via), "reason", "max redirects exceeded")
				return fmt.Errorf("stopped after %d redirects", domain.MaxRedirects)
			}
			target := nextReq.URL.String()
			if _, seen := visited[target]; seen {
				logger.Event(p.log, slog.LevelWarn, logger.ComponentProbe, logger.EventProbeRedirect,
					"id", r.ID, "redirect_count", len(via), "to", target, "reason", "redirect loop")
				return fmt.Errorf("redirect loop detected: %s", target)
			}
			visited[target] = struct{}{}
			logger.Event(p.log, slog.LevelInfo, logger.ComponentProbe, logger.EventProbeRedirect,
				"id", r.ID, "redirect_count", len(via), "to", target)
			return nil
		},
	}

	start := time.Now()
	resp, doErr := client.Do(req)
	latencyMs := time.Since(start).Milliseconds()
	drainAndClose(resp)

	if doErr != nil {
		return p.finish(r, 0, latencyMs, doErr)
	}

	return p.finish(r, resp.StatusCode, latencyMs, nil)
}

func drainAndClose(resp *http.Response) {
	if resp == nil || resp.Body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

func (p *HTTPProber) finish(r domain.Resource, httpCode int, latencyMs int64, checkErr error) domain.CheckResult {
	status := domain.EvaluateStatus(httpCode, latencyMs, r.WarningThresholdMs, r.TimeoutMs, checkErr)
	errStr := ""
	if checkErr != nil {
		httpCode = 0
		errStr = checkErr.Error()
	}

	res := domain.CheckResult{
		Timestamp: time.Now().UTC(),
		ID:        r.ID,
		URL:       r.URL,
		Status:    status,
		HTTPCode:  httpCode,
		LatencyMs: latencyMs,
		Error:     errStr,
	}

	lvl := slog.LevelInfo
	switch status {
	case domain.StatusDegraded:
		lvl = slog.LevelWarn
	case domain.StatusDown:
		lvl = slog.LevelError
	}
	logger.Event(p.log, lvl, logger.ComponentProbe, logger.EventProbeCompleted,
		"id", res.ID,
		"status", string(res.Status),
		"http_code", res.HTTPCode,
		"latency_ms", res.LatencyMs,
		"error", res.Error,
	)

	return res
}

var _ Prober = (*HTTPProber)(nil)
