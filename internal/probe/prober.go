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

// Prober — контракт виконання однієї HTTP/HTTPS GET-перевірки ресурсу.
// Реалізації мають бути безпечними для конкурентного виклику з багатьох горутин.
type Prober interface {
	Check(ctx context.Context, r domain.Resource) domain.CheckResult
}

// Option налаштовує параметри HTTPProber при створенні через New.
type Option func(*HTTPProber)

// WithTransport задає власний http.RoundTripper (наприклад, для довіри
// до TLS-сертифіката httptest.NewTLSServer або кастомного пулу з'єднань).
// Якщо rt == nil, опція ігнорується та зберігається поточний транспорт.
func WithTransport(rt http.RoundTripper) Option {
	return func(p *HTTPProber) {
		if rt != nil {
			p.transport = rt
		}
	}
}

// WithLogger задає системний логер для подій probe.start, probe.redirect і
// probe.completed. Якщо l == nil, опція ігнорується та використовується logger.Nop().
func WithLogger(l *slog.Logger) Option {
	return func(p *HTTPProber) {
		if l != nil {
			p.log = l
		}
	}
}

// HTTPProber — потокобезпечна реалізація Prober поверх стандартного net/http.
// Не виконує retries/backoff і не аналізує тіло або заголовки відповіді
// (REQ-F-007, REQ-NF-008).
type HTTPProber struct {
	transport http.RoundTripper
	log       *slog.Logger
}

// New створює HTTPProber із http.DefaultTransport та logger.Nop() за замовчуванням,
// застосовуючи передані функціональні опції opts. Повернутий екземпляр безпечний
// для одночасного використання з кількох горутин.
func New(opts ...Option) *HTTPProber {
	p := &HTTPProber{transport: http.DefaultTransport, log: logger.Nop()}
	for _, o := range opts {
		o(p)
	}
	return p
}

// Check виконує рівно один HTTP/HTTPS GET до r.URL із дочірнім контекстом
// тайм-ауту r.TimeoutMs (скасовується також при скасуванні батьківського ctx),
// автоматично слідує максимум за domain.MaxRedirects (3) редиректами з виявленням
// циклів, дренує й закриває тіло відповіді без його аналізу та класифікує результат
// через domain.EvaluateStatus. Повторні спроби не виконуються; при тайм-ауті,
// мережевій помилці або помилці редиректу повертає StatusDown із HTTPCode == 0.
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
