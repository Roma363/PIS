// Package probe виконує рівно один HTTP/HTTPS GET на перевірку через стандартний
// net/http (REQ-F-007, REQ-F-008, REQ-NF-004, REQ-NF-008; RISK-002, RISK-005,
// RISK-006, RISK-011).
package probe

import (
	"context"
	"log/slog"
	"net/http"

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
	return func(p *HTTPProber) { p.transport = rt }
}

// WithLogger задає системний логер (події probe.start / probe.redirect / probe.completed).
func WithLogger(l *slog.Logger) Option {
	return func(p *HTTPProber) { p.log = l }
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
//
// TDD RED stub: реалізація після HUMAN TEST-GATE (TASK-011/TASK-013).
func (p *HTTPProber) Check(ctx context.Context, r domain.Resource) domain.CheckResult {
	_, _ = ctx, r
	return domain.CheckResult{}
}

var _ Prober = (*HTTPProber)(nil)
