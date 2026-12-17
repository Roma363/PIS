package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/Roma363/gouptime-pis/internal/domain"
)

// ConfigError — структурована помилка конфігурації (глосарій SRS: ConfigError).
//
// Index — індекс ресурсу в масиві resources (-1 для помилок рівня файлу/документа або API);
// Field — JSON-назва поля, що порушує інваріант ("" для помилок рівня файлу/документа);
// Reason — людиночитаний опис порушення;
// Invariant — true, коли порушено доменний міжпольовий інваріант (warning_threshold_ms >= timeout_ms).
type ConfigError struct {
	Index     int
	Field     string
	Reason    string
	Invariant bool
}

// Error реалізує інтерфейс error.
func (e *ConfigError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("config error: %s", e.Reason)
	}
	if e.Index < 0 {
		return fmt.Sprintf("config error: %s: %s", e.Field, e.Reason)
	}
	return fmt.Sprintf("config error: resources[%d].%s: %s", e.Index, e.Field, e.Reason)
}

// Unwrap дозволяє errors.Is(err, domain.ErrConfig).
func (e *ConfigError) Unwrap() error { return domain.ErrConfig }

var allowedResourceFields = map[string]struct{}{
	"id":                   {},
	"url":                  {},
	"interval_seconds":     {},
	"timeout_ms":           {},
	"warning_threshold_ms": {},
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// ParseResource розбирає та валідує JSON одного ресурсу (спільні правила для
// config.json і POST /api/v1/resources: REQ-F-002..006, REQ-API-002, RISK-013).
func ParseResource(data []byte) (domain.Resource, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return domain.Resource{}, &ConfigError{
			Index:  -1,
			Reason: "request body must not be empty",
		}
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return domain.Resource{}, &ConfigError{
			Index:  -1,
			Reason: "invalid JSON payload",
		}
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return domain.Resource{}, &ConfigError{
			Index:  -1,
			Reason: "unexpected trailing data after JSON object",
		}
	}

	return parseAndValidateResource(-1, raw, nil)
}

func parseAndValidateResource(index int, rawItem json.RawMessage, seenIDs map[string]struct{}) (domain.Resource, error) {
	if isJSONNull(rawItem) {
		return domain.Resource{}, &ConfigError{
			Index:  index,
			Reason: "resource entry must not be null",
		}
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(rawItem, &fields); err != nil || fields == nil {
		return domain.Resource{}, &ConfigError{
			Index:  index,
			Reason: "resource entry must be a JSON object",
		}
	}

	// Заборона невідомих полів ресурсу (additionalProperties: false).
	unknownKeys := make([]string, 0)
	for k := range fields {
		if _, ok := allowedResourceFields[k]; !ok {
			unknownKeys = append(unknownKeys, k)
		}
	}
	if len(unknownKeys) > 0 {
		slices.Sort(unknownKeys)
		return domain.Resource{}, &ConfigError{
			Index:  index,
			Field:  unknownKeys[0],
			Reason: "unknown field",
		}
	}

	id, err := parseRequiredString(fields, index, "id")
	if err != nil {
		return domain.Resource{}, err
	}
	if _, dup := seenIDs[id]; dup {
		return domain.Resource{}, &ConfigError{
			Index:  index,
			Field:  "id",
			Reason: fmt.Sprintf("duplicate resource id %q", id),
		}
	}

	rawURL, err := parseRequiredString(fields, index, "url")
	if err != nil {
		return domain.Resource{}, err
	}
	if err := validateHTTPURL(index, rawURL); err != nil {
		return domain.Resource{}, err
	}

	intervalSeconds, err := parseOptionalPositiveInt(fields, index, "interval_seconds", domain.DefaultIntervalSeconds)
	if err != nil {
		return domain.Resource{}, err
	}
	timeoutMs, err := parseOptionalPositiveInt(fields, index, "timeout_ms", domain.DefaultTimeoutMs)
	if err != nil {
		return domain.Resource{}, err
	}
	warningMs, err := parseOptionalPositiveInt(fields, index, "warning_threshold_ms", domain.DefaultWarningThresholdMs)
	if err != nil {
		return domain.Resource{}, err
	}

	if warningMs >= timeoutMs {
		return domain.Resource{}, &ConfigError{
			Index:     index,
			Field:     "warning_threshold_ms",
			Reason:    fmt.Sprintf("must be strictly less than timeout_ms (%d >= %d)", warningMs, timeoutMs),
			Invariant: true,
		}
	}

	return domain.Resource{
		ID:                 id,
		URL:                rawURL,
		IntervalSeconds:    intervalSeconds,
		TimeoutMs:          timeoutMs,
		WarningThresholdMs: warningMs,
	}, nil
}

func parseRequiredString(fields map[string]json.RawMessage, index int, field string) (string, error) {
	raw, ok := fields[field]
	if !ok {
		return "", &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "field is required",
		}
	}
	if isJSONNull(raw) {
		return "", &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "must not be null",
		}
	}
	var val string
	if err := json.Unmarshal(raw, &val); err != nil {
		return "", &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "must be a string",
		}
	}
	if strings.TrimSpace(val) == "" {
		return "", &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "must not be empty",
		}
	}
	return val, nil
}

func parseOptionalPositiveInt(fields map[string]json.RawMessage, index int, field string, defaultVal int) (int, error) {
	raw, ok := fields[field]
	if !ok {
		return defaultVal, nil
	}
	if isJSONNull(raw) {
		return 0, &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "must not be null",
		}
	}
	var val int
	if err := json.Unmarshal(raw, &val); err != nil {
		return 0, &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "must be an integer",
		}
	}
	if val <= 0 {
		return 0, &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "must be > 0",
		}
	}
	return val, nil
}

func validateHTTPURL(index int, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return &ConfigError{
			Index:  index,
			Field:  "url",
			Reason: fmt.Sprintf("invalid URL: %v", err),
		}
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return &ConfigError{
			Index:  index,
			Field:  "url",
			Reason: fmt.Sprintf("unsupported URL scheme %q (must be http or https)", u.Scheme),
		}
	}
	if u.Host == "" || u.Hostname() == "" || strings.ContainsAny(u.Host, " \t\r\n") {
		return &ConfigError{
			Index:  index,
			Field:  "url",
			Reason: "URL must contain a valid non-empty host",
		}
	}
	return nil
}
