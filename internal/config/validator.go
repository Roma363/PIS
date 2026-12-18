package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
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

// decodeSingleJSONValue читає рівно одне JSON-значення та відхиляє порожні або
// надлишкові дані після нього.
func decodeSingleJSONValue(
	data []byte,
	emptyReason string,
	invalidReason func(error) string,
	trailingReason string,
) (json.RawMessage, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, &ConfigError{
			Index:  -1,
			Reason: emptyReason,
		}
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return nil, &ConfigError{
			Index:  -1,
			Reason: invalidReason(err),
		}
	}

	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, &ConfigError{
			Index:  -1,
			Reason: trailingReason,
		}
	}

	return raw, nil
}

func parseJSONObject(index int, raw json.RawMessage, nullReason, nonObjectReason string) (map[string]json.RawMessage, error) {
	if isJSONNull(raw) {
		return nil, &ConfigError{
			Index:  index,
			Reason: nullReason,
		}
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, &ConfigError{
			Index:  index,
			Reason: nonObjectReason,
		}
	}
	return fields, nil
}

// firstUnknownField детерміновано (лексикографічно) знаходить перше невідоме поле без алокацій.
func firstUnknownField(fields map[string]json.RawMessage, allowed map[string]struct{}) (string, bool) {
	var minKey string
	found := false
	for k := range fields {
		if _, ok := allowed[k]; !ok {
			if !found || k < minKey {
				minKey = k
				found = true
			}
		}
	}
	return minKey, found
}

func lookupNonNullField(fields map[string]json.RawMessage, index int, field string) (json.RawMessage, bool, error) {
	raw, ok := fields[field]
	if !ok {
		return nil, false, nil
	}
	if isJSONNull(raw) {
		return nil, true, &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "must not be null",
		}
	}
	return raw, true, nil
}

// ParseResource розбирає та валідує JSON-об'єкт одного ресурсу за спільними
// правилами для config.json та POST /api/v1/resources (REQ-F-002..006,
// REQ-API-002, RISK-013): відхиляє порожнє тіло, null, невідомі поля,
// невалідні URL (лише http/https із непорожнім хостом), непозитивні числа
// та застосовує дефолти domain.Default* для пропущених числових полів.
//
// При помилці повертає *ConfigError (errors.Is(err, domain.ErrConfig) == true),
// де поле Invariant == true сигналізує порушення міжпольового інваріанта
// warning_threshold_ms >= timeout_ms (HTTP 422 CONFIG_ERROR в API замість
// HTTP 400 VALIDATION_ERROR для синтаксичних і польових порушень).
func ParseResource(data []byte) (domain.Resource, error) {
	raw, err := decodeSingleJSONValue(
		data,
		"request body must not be empty",
		func(error) string { return "invalid JSON payload" },
		"unexpected trailing data after JSON object",
	)
	if err != nil {
		return domain.Resource{}, err
	}

	return parseAndValidateResource(-1, raw, nil)
}

func parseAndValidateResource(index int, rawItem json.RawMessage, seenIDs map[string]struct{}) (domain.Resource, error) {
	fields, err := parseJSONObject(index, rawItem, "resource entry must not be null", "resource entry must be a JSON object")
	if err != nil {
		return domain.Resource{}, err
	}

	// Заборона невідомих полів ресурсу (additionalProperties: false).
	if unknown, ok := firstUnknownField(fields, allowedResourceFields); ok {
		return domain.Resource{}, &ConfigError{
			Index:  index,
			Field:  unknown,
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
	raw, ok, err := lookupNonNullField(fields, index, field)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", &ConfigError{
			Index:  index,
			Field:  field,
			Reason: "field is required",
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
	raw, ok, err := lookupNonNullField(fields, index, field)
	if err != nil {
		return 0, err
	}
	if !ok {
		return defaultVal, nil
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
