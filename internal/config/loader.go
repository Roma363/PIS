// Package config завантажує та валідує локальний config.json
// (REQ-F-001..006, REQ-NF-006). Валідація завершується до створення будь-яких
// робочих перевірок (Fail-Fast, RISK-004, RISK-013).
package config

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/Roma363/gouptime-pis/internal/domain"
)

// DefaultPath — шлях до конфігурації за замовчуванням (REQ-F-001).
const DefaultPath = "config.json"

var allowedRootFields = map[string]struct{}{
	"resources": {},
}

// LoadFile читає локальний файл конфігурації за шляхом path, виконує строгий
// парсинг через Parse, застосовує дефолти (REQ-F-005) та Fail-Fast валідацію
// (REQ-F-001..006, REQ-NF-006). Будь-яка помилка має тип *ConfigError і
// задовольняє errors.Is(err, domain.ErrConfig).
func LoadFile(path string) ([]domain.Resource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ConfigError{
			Index:  -1,
			Reason: fmt.Sprintf("cannot read config file %q: %v", path, err),
		}
	}
	return Parse(data)
}

// Parse розбирає JSON-документ конфігурації (об'єкт із єдиним обов'язковим
// полем "resources"), відхиляє null, невідомі поля та надлишкові хвостові дані,
// застосовує дефолти (REQ-F-005) і перевіряє унікальність id та пороги (REQ-F-002..006).
// Повертає *ConfigError (errors.Is(err, domain.ErrConfig)) при першому порушенні.
func Parse(data []byte) ([]domain.Resource, error) {
	rawRoot, err := decodeSingleJSONValue(
		data,
		"config JSON is empty",
		func(err error) string { return fmt.Sprintf("invalid config JSON: %v", err) },
		"unexpected trailing data after config JSON object",
	)
	if err != nil {
		return nil, err
	}

	root, err := parseJSONObject(-1, rawRoot, "config root must be a JSON object", "config root must be a JSON object")
	if err != nil {
		return nil, err
	}

	// Заборона невідомих полів верхнього рівня (additionalProperties: false).
	if unknown, ok := firstUnknownField(root, allowedRootFields); ok {
		return nil, &ConfigError{
			Index:  -1,
			Reason: fmt.Sprintf("unknown field %q", unknown),
		}
	}

	rawResources, hasResources, err := lookupNonNullField(root, -1, "resources")
	if err != nil {
		return nil, &ConfigError{
			Index:  -1,
			Reason: `"resources" must not be null`,
		}
	}
	if !hasResources {
		return nil, &ConfigError{
			Index:  -1,
			Reason: `missing required field "resources"`,
		}
	}

	var rawItems []json.RawMessage
	if err := json.Unmarshal(rawResources, &rawItems); err != nil {
		return nil, &ConfigError{
			Index:  -1,
			Reason: fmt.Sprintf(`"resources" must be an array: %v`, err),
		}
	}

	resources := make([]domain.Resource, 0, len(rawItems))
	seenIDs := make(map[string]struct{}, len(rawItems))

	for i, rawItem := range rawItems {
		res, err := parseAndValidateResource(i, rawItem, seenIDs)
		if err != nil {
			return nil, err
		}
		seenIDs[res.ID] = struct{}{}
		resources = append(resources, res)
	}

	return resources, nil
}
