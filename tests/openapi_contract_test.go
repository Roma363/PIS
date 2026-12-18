package tests

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Minimal indentation-based YAML parser sufficient for spec/openapi.yaml without external dependencies (RISK-011).

type yamlLine struct {
	indent int
	text   string
	lineNo int
}

func parseYAMLDocument(data []byte) (map[string]any, error) {
	rawLines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	lines := make([]yamlLine, 0, len(rawLines))
	for i, raw := range rawLines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		lines = append(lines, yamlLine{
			indent: indent,
			text:   raw[indent:],
			lineNo: i + 1,
		})
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("empty YAML document")
	}
	val, next, err := parseYAMLBlock(lines, 0, lines[0].indent)
	if err != nil {
		return nil, err
	}
	if next != len(lines) {
		return nil, fmt.Errorf("unexpected trailing YAML at line %d", lines[next].lineNo)
	}
	root, ok := val.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("YAML root must be a mapping, got %T", val)
	}
	return root, nil
}

func parseYAMLBlock(lines []yamlLine, idx int, baseIndent int) (any, int, error) {
	if idx >= len(lines) {
		return nil, idx, nil
	}
	if strings.HasPrefix(lines[idx].text, "- ") || lines[idx].text == "-" {
		return parseYAMLSequence(lines, idx, baseIndent)
	}
	return parseYAMLMapping(lines, idx, baseIndent)
}

func parseYAMLSequence(lines []yamlLine, idx int, baseIndent int) ([]any, int, error) {
	result := make([]any, 0)
	for idx < len(lines) {
		ln := lines[idx]
		if ln.indent < baseIndent {
			break
		}
		if ln.indent > baseIndent {
			return nil, idx, fmt.Errorf("unexpected indentation in sequence at line %d", ln.lineNo)
		}
		if ln.text != "-" && !strings.HasPrefix(ln.text, "- ") {
			break
		}

		rest := ""
		if len(ln.text) > 2 {
			rest = strings.TrimSpace(ln.text[2:])
		}
		idx++

		if rest == "" {
			if idx < len(lines) && lines[idx].indent > baseIndent {
				item, next, err := parseYAMLBlock(lines, idx, lines[idx].indent)
				if err != nil {
					return nil, next, err
				}
				result = append(result, item)
				idx = next
			} else {
				result = append(result, nil)
			}
			continue
		}

		if k, v, ok := splitYAMLKeyValue(rest); ok {
			itemMap := make(map[string]any)
			itemIndent := baseIndent + 2
			val, next, err := parseYAMLValue(lines, idx, itemIndent, v)
			if err != nil {
				return nil, next, err
			}
			itemMap[k] = val
			idx = next

			if idx < len(lines) && lines[idx].indent >= itemIndent {
				extra, nextIdx, err := parseYAMLMapping(lines, idx, lines[idx].indent)
				if err != nil {
					return nil, nextIdx, err
				}
				for ek, ev := range extra {
					itemMap[ek] = ev
				}
				idx = nextIdx
			}
			result = append(result, itemMap)
			continue
		}

		scalar, err := parseYAMLScalar(rest)
		if err != nil {
			return nil, idx, fmt.Errorf("line %d: %w", ln.lineNo, err)
		}
		result = append(result, scalar)
	}
	return result, idx, nil
}

func parseYAMLMapping(lines []yamlLine, idx int, baseIndent int) (map[string]any, int, error) {
	result := make(map[string]any)
	for idx < len(lines) {
		ln := lines[idx]
		if ln.indent < baseIndent {
			break
		}
		if ln.indent > baseIndent {
			return nil, idx, fmt.Errorf("unexpected indentation in mapping at line %d", ln.lineNo)
		}
		if strings.HasPrefix(ln.text, "- ") || ln.text == "-" {
			break
		}
		k, v, ok := splitYAMLKeyValue(ln.text)
		if !ok {
			return nil, idx, fmt.Errorf("expected key: value at line %d: %q", ln.lineNo, ln.text)
		}
		idx++
		val, next, err := parseYAMLValue(lines, idx, baseIndent, v)
		if err != nil {
			return nil, next, fmt.Errorf("line %d (%s): %w", ln.lineNo, k, err)
		}
		result[k] = val
		idx = next
	}
	return result, idx, nil
}

func parseYAMLValue(lines []yamlLine, idx int, parentIndent int, rawVal string) (any, int, error) {
	val := stripInlineYAMLComment(strings.TrimSpace(rawVal))
	if val == "|" || val == "|-" || val == ">" {
		var sb strings.Builder
		if idx >= len(lines) || lines[idx].indent <= parentIndent {
			return "", idx, nil
		}
		blockIndent := lines[idx].indent
		first := true
		for idx < len(lines) && lines[idx].indent >= blockIndent {
			if !first {
				sb.WriteByte('\n')
			}
			first = false
			extraSpaces := lines[idx].indent - blockIndent
			if extraSpaces > 0 {
				sb.WriteString(strings.Repeat(" ", extraSpaces))
			}
			sb.WriteString(lines[idx].text)
			idx++
		}
		return sb.String(), idx, nil
	}

	if val == "" {
		if idx < len(lines) && lines[idx].indent > parentIndent {
			return parseYAMLBlock(lines, idx, lines[idx].indent)
		}
		return nil, idx, nil
	}

	scalar, err := parseYAMLScalar(val)
	if err != nil {
		return nil, idx, err
	}
	return scalar, idx, nil
}

func splitYAMLKeyValue(s string) (string, string, bool) {
	inSingle := false
	inDouble := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if c == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if c == ':' && !inSingle && !inDouble {
			if i+1 == len(s) || s[i+1] == ' ' {
				key := strings.TrimSpace(s[:i])
				key = unquoteYAMLString(key)
				val := ""
				if i+1 < len(s) {
					val = strings.TrimSpace(s[i+1:])
				}
				return key, val, true
			}
		}
	}
	return "", "", false
}

func stripInlineYAMLComment(s string) string {
	inSingle := false
	inDouble := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\'' && !inDouble {
			inSingle = !inSingle
		} else if c == '"' && !inSingle {
			inDouble = !inDouble
		} else if c == '#' && !inSingle && !inDouble && (i == 0 || s[i-1] == ' ') {
			return strings.TrimSpace(s[:i])
		}
	}
	return s
}

func unquoteYAMLString(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
		return s[1 : len(s)-1]
	}
	return s
}

func parseYAMLScalar(s string) (any, error) {
	if s == "[]" {
		return []any{}, nil
	}
	if s == "{}" {
		return map[string]any{}, nil
	}
	if (strings.HasPrefix(s, "'") && strings.HasSuffix(s, "'")) ||
		(strings.HasPrefix(s, "\"") && strings.HasSuffix(s, "\"")) {
		return unquoteYAMLString(s), nil
	}
	switch s {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null", "~":
		return nil, nil
	}
	if iv, err := strconv.ParseInt(s, 10, 64); err == nil {
		return iv, nil
	}
	return s, nil
}

// OpenAPI navigation and schema validation helpers.

func loadOpenAPISpec(t *testing.T) map[string]any {
	t.Helper()
	specPath := filepath.Join("..", "spec", "openapi.yaml")
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("failed to read %s: %v", specPath, err)
	}
	doc, err := parseYAMLDocument(raw)
	if err != nil {
		t.Fatalf("failed to parse %s: %v", specPath, err)
	}
	return doc
}

func resolveRef(doc map[string]any, node map[string]any) (map[string]any, error) {
	refVal, hasRef := node["$ref"]
	if !hasRef {
		return node, nil
	}
	ref, ok := refVal.(string)
	if !ok || !strings.HasPrefix(ref, "#/") {
		return nil, fmt.Errorf("unsupported $ref: %v", refVal)
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var cur any = doc
	for _, p := range parts {
		p = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("cannot traverse $ref %s at %q", ref, p)
		}
		next, exists := m[p]
		if !exists {
			return nil, fmt.Errorf("$ref %s missing key %q", ref, p)
		}
		cur = next
	}
	target, ok := cur.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("$ref %s did not resolve to mapping", ref)
	}
	return target, nil
}

func getMap(t *testing.T, m map[string]any, keys ...string) map[string]any {
	t.Helper()
	cur := m
	for _, k := range keys {
		raw, exists := cur[k]
		if !exists {
			t.Fatalf("missing key %q in path %v", k, keys)
		}
		next, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("key %q in path %v is %T, expected map[string]any", k, keys, raw)
		}
		cur = next
	}
	return cur
}

func validateAgainstOpenAPISchema(doc map[string]any, schema map[string]any, val any, path string) []string {
	resolved, err := resolveRef(doc, schema)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", path, err)}
	}

	if val == nil {
		if nullable, ok := resolved["nullable"].(bool); ok && nullable {
			return nil
		}
		return []string{fmt.Sprintf("%s: value must not be null (nullable: false)", path)}
	}

	schemaType, _ := resolved["type"].(string)
	var violations []string

	switch schemaType {
	case "object":
		obj, ok := val.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: expected object, got %T", path, val)}
		}
		if reqRaw, ok := resolved["required"].([]any); ok {
			for _, r := range reqRaw {
				reqField := fmt.Sprint(r)
				if _, exists := obj[reqField]; !exists {
					violations = append(violations, fmt.Sprintf("%s.%s: required field is missing", path, reqField))
				}
			}
		}
		props, _ := resolved["properties"].(map[string]any)
		disallowExtra, _ := resolved["additionalProperties"].(bool)
		hasAddProps := false
		if _, exists := resolved["additionalProperties"]; exists {
			hasAddProps = true
		}
		for k, v := range obj {
			propRaw, exists := props[k]
			if !exists {
				if hasAddProps && !disallowExtra {
					violations = append(violations, fmt.Sprintf("%s.%s: additional property is not allowed", path, k))
				}
				continue
			}
			propSchema, ok := propRaw.(map[string]any)
			if !ok {
				violations = append(violations, fmt.Sprintf("%s.%s: invalid property schema", path, k))
				continue
			}
			violations = append(violations, validateAgainstOpenAPISchema(doc, propSchema, v, path+"."+k)...)
		}

	case "array":
		arr, ok := val.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: expected array, got %T", path, val)}
		}
		if itemSchema, ok := resolved["items"].(map[string]any); ok {
			for i, item := range arr {
				violations = append(violations, validateAgainstOpenAPISchema(doc, itemSchema, item, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}

	case "string":
		s, ok := val.(string)
		if !ok {
			return []string{fmt.Sprintf("%s: expected string, got %T", path, val)}
		}
		if minLen, ok := toInt64(resolved["minLength"]); ok && int64(len(s)) < minLen {
			violations = append(violations, fmt.Sprintf("%s: length %d < minLength %d", path, len(s), minLen))
		}
		if enumRaw, ok := resolved["enum"].([]any); ok {
			matched := false
			for _, e := range enumRaw {
				if fmt.Sprint(e) == s {
					matched = true
					break
				}
			}
			if !matched {
				violations = append(violations, fmt.Sprintf("%s: value %q not in enum %v", path, s, enumRaw))
			}
		}
		if pat, ok := resolved["pattern"].(string); ok {
			re, err := regexp.Compile(pat)
			if err != nil {
				violations = append(violations, fmt.Sprintf("%s: invalid regex pattern %q: %v", path, pat, err))
			} else if !re.MatchString(s) {
				violations = append(violations, fmt.Sprintf("%s: value %q does not match pattern %q", path, s, pat))
			}
		}
		if format, ok := resolved["format"].(string); ok {
			switch format {
			case "uri":
				u, err := url.ParseRequestURI(s)
				if err != nil || u.Scheme == "" || u.Host == "" {
					violations = append(violations, fmt.Sprintf("%s: value %q is not a valid URI with host", path, s))
				}
			case "date-time":
				if _, err := time.Parse(time.RFC3339, s); err != nil {
					violations = append(violations, fmt.Sprintf("%s: value %q is not RFC3339 date-time: %v", path, s, err))
				}
			}
		}

	case "integer":
		iv, ok := toInt64(val)
		if !ok {
			return []string{fmt.Sprintf("%s: expected integer, got %T (%v)", path, val, val)}
		}
		if minVal, ok := toInt64(resolved["minimum"]); ok && iv < minVal {
			violations = append(violations, fmt.Sprintf("%s: value %d < minimum %d", path, iv, minVal))
		}
	}

	return violations
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		if math.Trunc(n) != n {
			return 0, false
		}
		return int64(n), true
	default:
		return 0, false
	}
}

func mustUnmarshalJSON(t *testing.T, payload string) any {
	t.Helper()
	var out any
	if err := json.Unmarshal([]byte(payload), &out); err != nil {
		t.Fatalf("failed to unmarshal JSON payload %s: %v", payload, err)
	}
	return out
}

// --- Contract Tests for API-GATE (Stage 0) ---

// TC-OAPI-001 (REQ-API-001..005): перевірка версії OpenAPI 3.0.3, базових 6 операцій,
// їхніх operationId та задокументованих HTTP-кодів відповідей.
func TestOpenAPIContract_MetadataAndSixOperations(t *testing.T) {
	doc := loadOpenAPISpec(t)

	if got := fmt.Sprint(doc["openapi"]); got != "3.0.3" {
		t.Fatalf("expected openapi 3.0.3, got %q", got)
	}

	expectedOps := []struct {
		path          string
		method        string
		operationID   string
		expectedCodes []string
	}{
		{"/api/v1/resources", "get", "listResources", []string{"200", "400"}},
		{"/api/v1/resources", "post", "createResource", []string{"201", "400", "409", "422"}},
		{"/api/v1/resources/{id}", "get", "getResourceById", []string{"200", "404"}},
		{"/api/v1/resources/{id}", "delete", "deleteResource", []string{"204", "404"}},
		{"/api/v1/resources/{id}/checks", "post", "runResourceCheck", []string{"200", "404"}},
		{"/api/v1/resources/{id}/results", "get", "getResourceLastResult", []string{"200", "404"}},
	}

	paths := getMap(t, doc, "paths")
	for _, exp := range expectedOps {
		op := getMap(t, paths, exp.path, exp.method)
		if gotID := fmt.Sprint(op["operationId"]); gotID != exp.operationID {
			t.Errorf("%s %s: expected operationId=%q, got %q", strings.ToUpper(exp.method), exp.path, exp.operationID, gotID)
		}
		responses := getMap(t, op, "responses")
		for _, code := range exp.expectedCodes {
			if _, ok := responses[code]; !ok {
				t.Errorf("%s %s (%s): missing documented HTTP response %s", strings.ToUpper(exp.method), exp.path, exp.operationID, code)
			}
		}
	}
}

// TC-OAPI-002 (REQ-API-005): перевірка схеми ErrorResponse, ErrorCode та ErrorDetail.
func TestOpenAPIContract_ErrorResponseSchemaDefinition(t *testing.T) {
	doc := loadOpenAPISpec(t)

	errSchema := getMap(t, doc, "components", "schemas", "ErrorResponse")
	if got := fmt.Sprint(errSchema["type"]); got != "object" {
		t.Fatalf("ErrorResponse.type: expected object, got %q", got)
	}
	if addProps, ok := errSchema["additionalProperties"].(bool); !ok || addProps {
		t.Errorf("ErrorResponse.additionalProperties: expected false, got %v", errSchema["additionalProperties"])
	}

	reqRaw, ok := errSchema["required"].([]any)
	if !ok {
		t.Fatalf("ErrorResponse.required must be a list, got %T", errSchema["required"])
	}
	wantReq := []string{"timestamp", "code", "message"}
	if len(reqRaw) != len(wantReq) {
		t.Fatalf("ErrorResponse.required: expected %v, got %v", wantReq, reqRaw)
	}
	for i, w := range wantReq {
		if fmt.Sprint(reqRaw[i]) != w {
			t.Errorf("ErrorResponse.required[%d]: expected %q, got %q", i, w, fmt.Sprint(reqRaw[i]))
		}
	}

	props := getMap(t, errSchema, "properties")
	tsProp := getMap(t, props, "timestamp")
	if fmt.Sprint(tsProp["type"]) != "string" || fmt.Sprint(tsProp["format"]) != "date-time" {
		t.Errorf("ErrorResponse.timestamp must be string(date-time), got %v", tsProp)
	}
	if nullable, ok := tsProp["nullable"].(bool); !ok || nullable {
		t.Errorf("ErrorResponse.timestamp must have nullable: false")
	}

	codeProp := getMap(t, props, "code")
	if gotRef := fmt.Sprint(codeProp["$ref"]); gotRef != "#/components/schemas/ErrorCode" {
		t.Errorf("ErrorResponse.code expected $ref to ErrorCode, got %q", gotRef)
	}
	errCodeSchema := getMap(t, doc, "components", "schemas", "ErrorCode")
	enumRaw, ok := errCodeSchema["enum"].([]any)
	if !ok {
		t.Fatalf("ErrorCode.enum missing")
	}
	wantCodes := map[string]bool{
		"CONFIG_ERROR":          true,
		"VALIDATION_ERROR":      true,
		"DUPLICATE_RESOURCE_ID": true,
		"RESOURCE_NOT_FOUND":    true,
	}
	if len(enumRaw) != len(wantCodes) {
		t.Errorf("ErrorCode.enum expected 4 values, got %v", enumRaw)
	}
	for _, c := range enumRaw {
		if !wantCodes[fmt.Sprint(c)] {
			t.Errorf("unexpected ErrorCode enum value %q", fmt.Sprint(c))
		}
	}

	msgProp := getMap(t, props, "message")
	if minLen, ok := toInt64(msgProp["minLength"]); !ok || minLen < 1 {
		t.Errorf("ErrorResponse.message expected minLength >= 1, got %v", msgProp["minLength"])
	}

	detailsProp := getMap(t, props, "details")
	if fmt.Sprint(detailsProp["type"]) != "array" {
		t.Errorf("ErrorResponse.details expected array, got %v", detailsProp["type"])
	}
	itemsMap := getMap(t, detailsProp, "items")
	if gotRef := fmt.Sprint(itemsMap["$ref"]); gotRef != "#/components/schemas/ErrorDetail" {
		t.Errorf("ErrorResponse.details.items expected $ref to ErrorDetail, got %q", gotRef)
	}
	detailSchema := getMap(t, doc, "components", "schemas", "ErrorDetail")
	if addProps, ok := detailSchema["additionalProperties"].(bool); !ok || addProps {
		t.Errorf("ErrorDetail.additionalProperties: expected false, got %v", detailSchema["additionalProperties"])
	}
}

// TC-OAPI-003 (REQ-F-002, REQ-F-004, REQ-F-006, REQ-API-002, REQ-API-005; NEG-001/003/004):
// перевірка відхилення невалідних запитів схемою ResourceCreateRequest та мапінгу на 400 VALIDATION_ERROR.
func TestOpenAPIContract_NEG001_003_004_SchemaRejectsAndMapsTo400ValidationError(t *testing.T) {
	doc := loadOpenAPISpec(t)

	createOp := getMap(t, doc, "paths", "/api/v1/resources", "post")
	reqSchemaRef := getMap(t, createOp, "requestBody", "content", "application/json", "schema")
	if gotRef := fmt.Sprint(reqSchemaRef["$ref"]); gotRef != "#/components/schemas/ResourceCreateRequest" {
		t.Fatalf("unexpected createResource request schema $ref: %q", gotRef)
	}

	resp400 := getMap(t, createOp, "responses", "400", "content", "application/json")
	resp400SchemaRef := getMap(t, resp400, "schema")
	if gotRef := fmt.Sprint(resp400SchemaRef["$ref"]); gotRef != "#/components/schemas/ErrorResponse" {
		t.Fatalf("expected POST /api/v1/resources 400 response to reference ErrorResponse, got %q", gotRef)
	}
	examples400 := getMap(t, resp400, "examples")
	errorResponseSchema := getMap(t, doc, "components", "schemas", "ErrorResponse")

	cases := []struct {
		name               string
		scenarioID         string
		payload            string
		expectedExampleKey string
		expectedFieldPart  string
	}{
		{
			name:               "empty id",
			scenarioID:         "NEG-001",
			payload:            `{"id":"","url":"https://kpi.ua"}`,
			expectedExampleKey: "EmptyRequiredField",
			expectedFieldPart:  "$.id",
		},
		{
			name:               "missing id",
			scenarioID:         "NEG-001",
			payload:            `{"url":"https://kpi.ua"}`,
			expectedExampleKey: "EmptyRequiredField",
			expectedFieldPart:  "$.id",
		},
		{
			name:               "empty url",
			scenarioID:         "NEG-001",
			payload:            `{"id":"kpi-main","url":""}`,
			expectedExampleKey: "EmptyRequiredField",
			expectedFieldPart:  "$.url",
		},
		{
			name:               "missing url",
			scenarioID:         "NEG-001",
			payload:            `{"id":"kpi-main"}`,
			expectedExampleKey: "EmptyRequiredField",
			expectedFieldPart:  "$.url",
		},
		{
			name:               "unsupported ftp scheme",
			scenarioID:         "NEG-003",
			payload:            `{"id":"ftp-srv","url":"ftp://files.example.com/pub"}`,
			expectedExampleKey: "InvalidURLScheme",
			expectedFieldPart:  "$.url",
		},
		{
			name:               "missing url host",
			scenarioID:         "NEG-003",
			payload:            `{"id":"bad-host","url":"https:///only-path"}`,
			expectedExampleKey: "InvalidURLScheme",
			expectedFieldPart:  "$.url",
		},
		{
			name:               "malformed non-http url",
			scenarioID:         "NEG-003",
			payload:            `{"id":"bad-syntax","url":"not-a-valid-url"}`,
			expectedExampleKey: "InvalidURLScheme",
			expectedFieldPart:  "$.url",
		},
		{
			name:               "zero timeout_ms",
			scenarioID:         "NEG-004",
			payload:            `{"id":"bad-timeout","url":"https://kpi.ua","timeout_ms":0}`,
			expectedExampleKey: "NullOrNonPositiveValue",
			expectedFieldPart:  "$.timeout_ms",
		},
		{
			name:               "negative warning_threshold_ms",
			scenarioID:         "NEG-004",
			payload:            `{"id":"neg-threshold","url":"https://kpi.ua","warning_threshold_ms":-5}`,
			expectedExampleKey: "NullOrNonPositiveValue",
			expectedFieldPart:  "$.warning_threshold_ms",
		},
		{
			name:               "null timeout_ms",
			scenarioID:         "NEG-004",
			payload:            `{"id":"null-timeout","url":"https://kpi.ua","timeout_ms":null}`,
			expectedExampleKey: "NullOrNonPositiveValue",
			expectedFieldPart:  "$.timeout_ms",
		},
		{
			name:               "null interval_seconds",
			scenarioID:         "NEG-004",
			payload:            `{"id":"null-interval","url":"https://kpi.ua","interval_seconds":null}`,
			expectedExampleKey: "NullOrNonPositiveValue",
			expectedFieldPart:  "$.interval_seconds",
		},
	}

	for _, tc := range cases {
		t.Run(tc.scenarioID+"_"+tc.name, func(t *testing.T) {
			payloadVal := mustUnmarshalJSON(t, tc.payload)
			violations := validateAgainstOpenAPISchema(doc, reqSchemaRef, payloadVal, "$")
			if len(violations) == 0 {
				t.Fatalf("%s (%s): expected ResourceCreateRequest schema to REJECT payload %s, but got 0 violations", tc.scenarioID, tc.name, tc.payload)
			}
			matchedField := false
			for _, v := range violations {
				if strings.Contains(v, tc.expectedFieldPart) {
					matchedField = true
					break
				}
			}
			if !matchedField {
				t.Errorf("%s (%s): expected violation mentioning %q, got %v", tc.scenarioID, tc.name, tc.expectedFieldPart, violations)
			}

			ex := getMap(t, examples400, tc.expectedExampleKey)
			exVal := getMap(t, ex, "value")
			if gotCode := fmt.Sprint(exVal["code"]); gotCode != "VALIDATION_ERROR" {
				t.Errorf("%s: 400 example %s expected code=VALIDATION_ERROR, got %q", tc.scenarioID, tc.expectedExampleKey, gotCode)
			}
			if errViolations := validateAgainstOpenAPISchema(doc, errorResponseSchema, exVal, "$.400."+tc.expectedExampleKey); len(errViolations) > 0 {
				t.Errorf("%s: 400 example %s violates ErrorResponse schema: %v", tc.scenarioID, tc.expectedExampleKey, errViolations)
			}
		})
	}

	// Also verify additionalProperties: false rejects unknown fields.
	unknownPayload := mustUnmarshalJSON(t, `{"id":"kpi-main","url":"https://kpi.ua","unexpected_field":123}`)
	if violations := validateAgainstOpenAPISchema(doc, reqSchemaRef, unknownPayload, "$"); len(violations) == 0 {
		t.Errorf("expected ResourceCreateRequest to reject unknown property (additionalProperties: false)")
	}
}

// TC-OAPI-004 (REQ-F-003, REQ-F-005, REQ-F-006, REQ-API-001..005; NEG-002/005/006):
// перевірка дефолтів ResourceCreateRequest та прикладів помилок 409, 422 і 404.
func TestOpenAPIContract_NEG002_NEG005_NEG006_ErrorResponsesAndDefaults(t *testing.T) {
	doc := loadOpenAPISpec(t)
	errorResponseSchema := getMap(t, doc, "components", "schemas", "ErrorResponse")
	createOp := getMap(t, doc, "paths", "/api/v1/resources", "post")

	// Verify ResourceCreateRequest defaults (REQ-F-005).
	reqProps := getMap(t, doc, "components", "schemas", "ResourceCreateRequest", "properties")
	expectedDefaults := map[string]int64{
		"interval_seconds":     10,
		"timeout_ms":           2000,
		"warning_threshold_ms": 800,
	}
	for field, want := range expectedDefaults {
		prop := getMap(t, reqProps, field)
		got, ok := toInt64(prop["default"])
		if !ok || got != want {
			t.Errorf("ResourceCreateRequest.%s: expected default=%d, got %v", field, want, prop["default"])
		}
	}

	// NEG-002: 409 DUPLICATE_RESOURCE_ID
	ex409 := getMap(t, createOp, "responses", "409", "content", "application/json", "examples", "DuplicateResourceID", "value")
	if got := fmt.Sprint(ex409["code"]); got != "DUPLICATE_RESOURCE_ID" {
		t.Errorf("NEG-002: expected code=DUPLICATE_RESOURCE_ID, got %q", got)
	}
	if v := validateAgainstOpenAPISchema(doc, errorResponseSchema, ex409, "$.409"); len(v) > 0 {
		t.Errorf("NEG-002 example violates ErrorResponse: %v", v)
	}

	// NEG-005: 422 CONFIG_ERROR (cross-field invariant warning_threshold_ms >= timeout_ms)
	resp422 := getMap(t, createOp, "responses", "422")
	if !strings.Contains(fmt.Sprint(resp422["description"]), "warning_threshold_ms >= timeout_ms") {
		t.Errorf("NEG-005: 422 description should explicitly document warning_threshold_ms >= timeout_ms")
	}
	ex422 := getMap(t, resp422, "content", "application/json", "examples", "ThresholdExceedsTimeout", "value")
	if got := fmt.Sprint(ex422["code"]); got != "CONFIG_ERROR" {
		t.Errorf("NEG-005: expected code=CONFIG_ERROR, got %q", got)
	}
	if v := validateAgainstOpenAPISchema(doc, errorResponseSchema, ex422, "$.422"); len(v) > 0 {
		t.Errorf("NEG-005 example violates ErrorResponse: %v", v)
	}

	// NEG-006: 404 RESOURCE_NOT_FOUND referenced across all four {id} operations.
	idOps := [][2]string{
		{"/api/v1/resources/{id}", "get"},
		{"/api/v1/resources/{id}", "delete"},
		{"/api/v1/resources/{id}/checks", "post"},
		{"/api/v1/resources/{id}/results", "get"},
	}
	for _, opPair := range idOps {
		resp404Ref := getMap(t, doc, "paths", opPair[0], opPair[1], "responses", "404")
		resolved404, err := resolveRef(doc, resp404Ref)
		if err != nil {
			t.Fatalf("%s %s 404 $ref error: %v", opPair[1], opPair[0], err)
		}
		ex404 := getMap(t, resolved404, "content", "application/json", "examples", "ResourceNotFound", "value")
		if got := fmt.Sprint(ex404["code"]); got != "RESOURCE_NOT_FOUND" {
			t.Errorf("NEG-006 (%s %s): expected code=RESOURCE_NOT_FOUND, got %q", opPair[1], opPair[0], got)
		}
		if v := validateAgainstOpenAPISchema(doc, errorResponseSchema, ex404, "$.404"); len(v) > 0 {
			t.Errorf("NEG-006 (%s %s) example violates ErrorResponse: %v", opPair[1], opPair[0], v)
		}
	}
}

// TC-OAPI-005 (REQ-F-005..014, REQ-NF-007, REQ-API-001..004; POS-001..006, BDD-001..003):
// перевірка відповідності всіх позитивних та BDD-прикладів схемам OpenAPI.
func TestOpenAPIContract_POS_And_BDD_ExamplesConformToSchemas(t *testing.T) {
	doc := loadOpenAPISpec(t)
	reqCreateSchema := getMap(t, doc, "components", "schemas", "ResourceCreateRequest")
	resourceSchema := getMap(t, doc, "components", "schemas", "Resource")
	checkResultSchema := getMap(t, doc, "components", "schemas", "CheckResult")

	// POS-001: minimal create request & 201 response with defaults
	minReq := getMap(t, doc, "paths", "/api/v1/resources", "post", "requestBody", "content", "application/json", "examples", "MinimalWithDefaults", "value")
	if v := validateAgainstOpenAPISchema(doc, reqCreateSchema, minReq, "$.POS-001.req"); len(v) > 0 {
		t.Errorf("POS-001 MinimalWithDefaults request invalid: %v", v)
	}
	createdRes := getMap(t, doc, "paths", "/api/v1/resources", "post", "responses", "201", "content", "application/json", "examples", "CreatedWithDefaults", "value")
	if v := validateAgainstOpenAPISchema(doc, resourceSchema, createdRes, "$.POS-001.res"); len(v) > 0 {
		t.Errorf("POS-001 CreatedWithDefaults response invalid: %v", v)
	}

	// POS-002: listResources & getResourceById (ResourceItem example name verified against SSOT)
	listSchema := getMap(t, doc, "paths", "/api/v1/resources", "get", "responses", "200", "content", "application/json", "schema")
	listEx := getMap(t, doc, "paths", "/api/v1/resources", "get", "responses", "200", "content", "application/json", "examples", "ResourcesList")["value"]
	if v := validateAgainstOpenAPISchema(doc, listSchema, listEx, "$.POS-002.list"); len(v) > 0 {
		t.Errorf("POS-002 ResourcesList invalid: %v", v)
	}
	itemEx := getMap(t, doc, "paths", "/api/v1/resources/{id}", "get", "responses", "200", "content", "application/json", "examples", "ResourceItem", "value")
	if v := validateAgainstOpenAPISchema(doc, resourceSchema, itemEx, "$.POS-002.item"); len(v) > 0 {
		t.Errorf("POS-002 ResourceItem invalid: %v", v)
	}

	// POS-003..005 / BDD-001..003: CheckResult examples (exact 7 fields, RFC3339 UTC)
	reqFields, _ := checkResultSchema["required"].([]any)
	if len(reqFields) != 7 {
		t.Errorf("CheckResult schema expected exactly 7 required fields (REQ-F-013), got %d (%v)", len(reqFields), reqFields)
	}
	checkExamples := getMap(t, doc, "paths", "/api/v1/resources/{id}/checks", "post", "responses", "200", "content", "application/json", "examples")
	for _, key := range []string{"BDD-001-UP", "BDD-002-DEGRADED", "BDD-003-DOWN-Timeout", "BDD-003-DOWN-RedirectLimit"} {
		exVal := getMap(t, checkExamples, key, "value")
		if v := validateAgainstOpenAPISchema(doc, checkResultSchema, exVal, "$."+key); len(v) > 0 {
			t.Errorf("%s violates CheckResult schema: %v", key, v)
		}
	}

	lastResEx := getMap(t, doc, "paths", "/api/v1/resources/{id}/results", "get", "responses", "200", "content", "application/json", "examples", "LastResultUP", "value")
	if v := validateAgainstOpenAPISchema(doc, checkResultSchema, lastResEx, "$.LastResultUP"); len(v) > 0 {
		t.Errorf("LastResultUP violates CheckResult schema: %v", v)
	}

	// POS-006: DELETE 204 must have no body content
	del204 := getMap(t, doc, "paths", "/api/v1/resources/{id}", "delete", "responses", "204")
	if _, hasContent := del204["content"]; hasContent {
		t.Errorf("POS-006: DELETE 204 No Content must not define response body content")
	}
}

// TC-OAPI-ADD-001 (spec/addendum_001.md §6.2, §6.4; REQ-ADD-001..004):
// Статична контрактна верифікація оновлень spec/openapi.yaml v1.1.0:
// GET /api/v1/resources?status=..., GET /api/v1/summary, HealthSummary, ResourceStatusQueryParam та приклади.
func TestOpenAPIContract_Addendum001_SummaryAndStatusFilter(t *testing.T) {
	doc := loadOpenAPISpec(t)

	info := getMap(t, doc, "info")
	if got := fmt.Sprint(info["version"]); got != "1.1.0" {
		t.Errorf("[ADD-001] info.version = %q, want 1.1.0", got)
	}

	// 1. ResourceStatusQueryParam і прив'язка до GET /api/v1/resources.
	statusParam := getMap(t, doc, "components", "parameters", "ResourceStatusQueryParam")
	if fmt.Sprint(statusParam["name"]) != "status" || fmt.Sprint(statusParam["in"]) != "query" {
		t.Errorf("[REQ-ADD-001] ResourceStatusQueryParam must be query param named 'status', got %v", statusParam)
	}
	if req, ok := statusParam["required"].(bool); !ok || req {
		t.Errorf("[REQ-ADD-001] ResourceStatusQueryParam.required must be false, got %v", statusParam["required"])
	}
	paramSchema := getMap(t, statusParam, "schema")
	if gotRef := fmt.Sprint(paramSchema["$ref"]); gotRef != "#/components/schemas/AvailabilityStatus" {
		t.Errorf("[REQ-ADD-001/REQ-NF-007] ResourceStatusQueryParam.schema.$ref = %q, want AvailabilityStatus", gotRef)
	}

	listOp := getMap(t, doc, "paths", "/api/v1/resources", "get")
	listParams, ok := listOp["parameters"].([]any)
	if !ok || len(listParams) == 0 {
		t.Fatalf("[REQ-ADD-001] GET /api/v1/resources missing parameters list")
	}
	foundParamRef := false
	for _, p := range listParams {
		if pm, ok := p.(map[string]any); ok && fmt.Sprint(pm["$ref"]) == "#/components/parameters/ResourceStatusQueryParam" {
			foundParamRef = true
			break
		}
	}
	if !foundParamRef {
		t.Errorf("[REQ-ADD-001] GET /api/v1/resources does not reference #/components/parameters/ResourceStatusQueryParam")
	}

	// Перевірка нових прикладів 200 та 400 на GET /api/v1/resources.
	listSchema := getMap(t, listOp, "responses", "200", "content", "application/json", "schema")
	list200Examples := getMap(t, listOp, "responses", "200", "content", "application/json", "examples")
	for _, exKey := range []string{"FilteredByStatusDown", "EmptyFilteredList"} {
		exVal := getMap(t, list200Examples, exKey)["value"]
		if v := validateAgainstOpenAPISchema(doc, listSchema, exVal, "$.resources.200."+exKey); len(v) > 0 {
			t.Errorf("[REQ-ADD-001] example %s violates listResources 200 schema: %v", exKey, v)
		}
	}
	errorSchema := getMap(t, doc, "components", "schemas", "ErrorResponse")
	list400Examples := getMap(t, listOp, "responses", "400", "content", "application/json", "examples")
	for _, exKey := range []string{"InvalidStatusFilter", "UnsupportedQueryParam"} {
		exVal := getMap(t, list400Examples, exKey, "value")
		if fmt.Sprint(exVal["code"]) != "VALIDATION_ERROR" {
			t.Errorf("[REQ-ADD-002] example %s code = %v, want VALIDATION_ERROR", exKey, exVal["code"])
		}
		if v := validateAgainstOpenAPISchema(doc, errorSchema, exVal, "$.resources.400."+exKey); len(v) > 0 {
			t.Errorf("[REQ-ADD-002] example %s violates ErrorResponse: %v", exKey, v)
		}
	}

	// 2. GET /api/v1/summary (getHealthSummary) та схема HealthSummary.
	summaryOp := getMap(t, doc, "paths", "/api/v1/summary", "get")
	if gotID := fmt.Sprint(summaryOp["operationId"]); gotID != "getHealthSummary" {
		t.Errorf("[REQ-ADD-003] GET /api/v1/summary operationId = %q, want getHealthSummary", gotID)
	}
	sumReqs, _ := summaryOp["x-srs-requirements"].([]any)
	reqSet := map[string]bool{}
	for _, r := range sumReqs {
		reqSet[fmt.Sprint(r)] = true
	}
	for _, wantReq := range []string{"REQ-ADD-002", "REQ-ADD-003", "REQ-ADD-004"} {
		if !reqSet[wantReq] {
			t.Errorf("[REQ-ADD-003] GET /api/v1/summary x-srs-requirements missing %q", wantReq)
		}
	}

	sumSchema := getMap(t, doc, "components", "schemas", "HealthSummary")
	if addProps, ok := sumSchema["additionalProperties"].(bool); !ok || addProps {
		t.Errorf("[REQ-ADD-003] HealthSummary.additionalProperties must be false, got %v", sumSchema["additionalProperties"])
	}
	wantFields := []string{"total", "up", "degraded", "down", "pending"}
	reqFields, ok := sumSchema["required"].([]any)
	if !ok || len(reqFields) != len(wantFields) {
		t.Fatalf("[REQ-ADD-003] HealthSummary.required = %v, want 5 fields %v", sumSchema["required"], wantFields)
	}
	sumProps := getMap(t, sumSchema, "properties")
	for i, f := range wantFields {
		if fmt.Sprint(reqFields[i]) != f {
			t.Errorf("[REQ-ADD-003] HealthSummary.required[%d] = %q, want %q", i, fmt.Sprint(reqFields[i]), f)
		}
		prop := getMap(t, sumProps, f)
		if fmt.Sprint(prop["type"]) != "integer" {
			t.Errorf("[REQ-ADD-003] HealthSummary.%s.type = %v, want integer", f, prop["type"])
		}
		if minV, ok := toInt64(prop["minimum"]); !ok || minV != 0 {
			t.Errorf("[REQ-ADD-003] HealthSummary.%s.minimum = %v, want 0", f, prop["minimum"])
		}
		if nullable, ok := prop["nullable"].(bool); !ok || nullable {
			t.Errorf("[REQ-ADD-003] HealthSummary.%s.nullable must be false", f)
		}
	}

	// Перевірка прикладів 200 та 400 на GET /api/v1/summary.
	sum200Examples := getMap(t, summaryOp, "responses", "200", "content", "application/json", "examples")
	for _, exKey := range []string{"MixedHealthSummary", "EmptyHealthSummary"} {
		exVal := getMap(t, sum200Examples, exKey, "value")
		if v := validateAgainstOpenAPISchema(doc, sumSchema, exVal, "$.summary.200."+exKey); len(v) > 0 {
			t.Errorf("[REQ-ADD-003] example %s violates HealthSummary: %v", exKey, v)
		}
	}
	sum400Ex := getMap(t, summaryOp, "responses", "400", "content", "application/json", "examples", "UnsupportedSummaryQueryParam", "value")
	if v := validateAgainstOpenAPISchema(doc, errorSchema, sum400Ex, "$.summary.400"); len(v) > 0 {
		t.Errorf("[REQ-ADD-002] UnsupportedSummaryQueryParam violates ErrorResponse: %v", v)
	}

	// Негативна перевірка схеми HealthSummary: від'ємне значення та зайве поле відхиляються.
	if v := validateAgainstOpenAPISchema(doc, sumSchema, mustUnmarshalJSON(t, `{"total":-1,"up":0,"degraded":0,"down":0,"pending":0}`), "$"); len(v) == 0 {
		t.Errorf("[REQ-ADD-003] HealthSummary schema must reject negative integer")
	}
	if v := validateAgainstOpenAPISchema(doc, sumSchema, mustUnmarshalJSON(t, `{"total":0,"up":0,"degraded":0,"down":0,"pending":0,"extra":1}`), "$"); len(v) == 0 {
		t.Errorf("[REQ-ADD-003] HealthSummary schema must reject additionalProperties")
	}
}
