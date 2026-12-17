// Package config завантажує та валідує локальний config.json
// (REQ-F-001..006, REQ-NF-006). Валідація завершується до створення будь-яких
// робочих перевірок (Fail-Fast, RISK-004, RISK-013).
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/Roma363/gouptime-pis/internal/domain"
)

// DefaultPath — шлях до конфігурації за замовчуванням (REQ-F-001).
const DefaultPath = "config.json"

// LoadFile читає config.json з локального диску, застосовує дефолти та
// виконує Fail-Fast валідацію. Будь-яка помилка задовольняє
// errors.Is(err, domain.ErrConfig).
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

// Parse розбирає вміст config.json (строгий парсинг: missing vs null vs unknown),
// застосовує дефолти (REQ-F-005) та валідує (REQ-F-002..006).
func Parse(data []byte) ([]domain.Resource, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, &ConfigError{
			Index:  -1,
			Reason: "config JSON is empty",
		}
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	var root map[string]json.RawMessage
	if err := dec.Decode(&root); err != nil {
		return nil, &ConfigError{
			Index:  -1,
			Reason: fmt.Sprintf("invalid config JSON: %v", err),
		}
	}
	if root == nil {
		return nil, &ConfigError{
			Index:  -1,
			Reason: "config root must be a JSON object",
		}
	}

	// Перевірка відсутності зайвих даних після кореневого JSON-об'єкта.
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, &ConfigError{
			Index:  -1,
			Reason: "unexpected trailing data after config JSON object",
		}
	}

	// Заборона невідомих полів верхнього рівня (additionalProperties: false).
	for k := range root {
		if k != "resources" {
			return nil, &ConfigError{
				Index:  -1,
				Reason: fmt.Sprintf("unknown field %q", k),
			}
		}
	}

	rawResources, ok := root["resources"]
	if !ok {
		return nil, &ConfigError{
			Index:  -1,
			Reason: `missing required field "resources"`,
		}
	}
	if isJSONNull(rawResources) {
		return nil, &ConfigError{
			Index:  -1,
			Reason: `"resources" must not be null`,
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
