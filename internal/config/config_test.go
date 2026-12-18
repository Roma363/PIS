package config_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Roma363/gouptime-pis/internal/config"
	"github.com/Roma363/gouptime-pis/internal/domain"
)

// ---------- helpers ----------

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("setup: write config: %v", err)
	}
	return path
}

// assertConfigError перевіряє, що err є ConfigError (errors.Is(err, domain.ErrConfig))
// і що resources == nil (Fail-Fast: жодного частково валідного результату).
func assertConfigError(t *testing.T, req string, res []domain.Resource, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("[%s] expected ConfigError, got nil error and %d resources", req, len(res))
	}
	if !errors.Is(err, domain.ErrConfig) {
		t.Fatalf("[%s] expected errors.Is(err, domain.ErrConfig), got: %v", req, err)
	}
	if res != nil {
		t.Fatalf("[%s] expected nil resources on ConfigError (Fail-Fast), got %+v", req, res)
	}
}

// assertFieldError додатково перевіряє, що спрацювало саме очікуване правило
// (захист від «правильної помилки з неправильної причини», RISK-009).
func assertFieldError(t *testing.T, req string, res []domain.Resource, err error, wantIndex int, wantField string) {
	t.Helper()
	assertConfigError(t, req, res, err)
	var ce *config.ConfigError
	if !errors.As(err, &ce) {
		t.Fatalf("[%s] expected *config.ConfigError, got %T: %v", req, err, err)
	}
	if ce.Field != wantField || ce.Index != wantIndex {
		t.Fatalf("[%s] ConfigError at resources[%d].%q, want resources[%d].%q (reason: %s)",
			req, ce.Index, ce.Field, wantIndex, wantField, ce.Reason)
	}
}

func mustLoad(t *testing.T, req, content string) []domain.Resource {
	t.Helper()
	res, err := config.LoadFile(writeConfig(t, content))
	if err != nil {
		t.Fatalf("[%s] LoadFile returned unexpected error: %v", req, err)
	}
	return res
}

// ---------- REQ-F-001: локальний config.json ----------

// TC-CFG-001
func TestLoadFile_MissingFile_ConfigError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist", "config.json")
	res, err := config.LoadFile(path)
	assertConfigError(t, "REQ-F-001", res, err)
}

// TC-CFG-002
func TestLoadFile_UnreadableFile_ConfigError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	path := writeConfig(t, `{"resources":[{"id":"a","url":"https://example.com"}]}`)
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("setup: chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	res, err := config.LoadFile(path)
	assertConfigError(t, "REQ-F-001", res, err)
}

// TC-CFG-003
func TestLoadFile_PathIsDirectory_ConfigError(t *testing.T) {
	res, err := config.LoadFile(t.TempDir())
	assertConfigError(t, "REQ-F-001", res, err)
}

// TC-CFG-004
func TestLoadFile_MalformedJSON_ConfigError(t *testing.T) {
	cases := map[string]string{
		"empty_file":       ``,
		"truncated":        `{"resources":[{"id":"a","url":"https://example.com"}`,
		"trailing_comma":   `{"resources":[{"id":"a","url":"https://example.com",}]}`,
		"not_an_object":    `[1,2,3]`,
		"trailing_garbage": `{"resources":[{"id":"a","url":"https://example.com"}]} xyz`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := config.LoadFile(writeConfig(t, content))
			assertConfigError(t, "REQ-F-001", res, err)
		})
	}
}

// ---------- REQ-F-002: resources, непорожні id/url ----------

// TC-CFG-005
func TestLoadFile_ResourcesMissingOrNull_ConfigError(t *testing.T) {
	cases := map[string]string{
		"no_resources_key": `{}`,
		"resources_null":   `{"resources": null}`,
		"resources_object": `{"resources": {"id":"a","url":"https://example.com"}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := config.LoadFile(writeConfig(t, content))
			assertConfigError(t, "REQ-F-002", res, err)
		})
	}
}

// TC-CFG-006
func TestLoadFile_EmptyOrMissingIDOrURL_ConfigError(t *testing.T) {
	cases := []struct {
		name, content, field string
	}{
		{"missing_id", `{"resources":[{"url":"https://example.com"}]}`, "id"},
		{"empty_id", `{"resources":[{"id":"","url":"https://example.com"}]}`, "id"},
		{"null_id", `{"resources":[{"id":null,"url":"https://example.com"}]}`, "id"},
		{"missing_url", `{"resources":[{"id":"a"}]}`, "url"},
		{"empty_url", `{"resources":[{"id":"a","url":""}]}`, "url"},
		{"null_url", `{"resources":[{"id":"a","url":null}]}`, "url"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := config.LoadFile(writeConfig(t, tc.content))
			assertFieldError(t, "REQ-F-002", res, err, 0, tc.field)
		})
	}
}

// TC-CFG-007: помилка в другому ресурсі вказує правильний індекс і відкидає всю конфігурацію.
func TestLoadFile_InvalidSecondResource_FailsWhole(t *testing.T) {
	content := `{"resources":[
		{"id":"ok","url":"https://example.com"},
		{"id":"bad","url":""}
	]}`
	res, err := config.LoadFile(writeConfig(t, content))
	assertFieldError(t, "REQ-F-002/REQ-NF-006", res, err, 1, "url")
}

// ---------- REQ-F-003: унікальність id ----------

// TC-CFG-008
func TestLoadFile_DuplicateID_ConfigError(t *testing.T) {
	content := `{"resources":[
		{"id":"dup","url":"https://example.com"},
		{"id":"other","url":"https://example.org"},
		{"id":"dup","url":"https://example.net"}
	]}`
	res, err := config.LoadFile(writeConfig(t, content))
	assertFieldError(t, "REQ-F-003", res, err, 2, "id")
}

// ---------- REQ-F-004: коректний HTTP/HTTPS URL ----------

// TC-CFG-009
func TestLoadFile_InvalidURL_ConfigError(t *testing.T) {
	urls := map[string]string{
		"ftp_scheme":       "ftp://example.com/file",
		"file_scheme":      "file:///etc/passwd",
		"ws_scheme":        "ws://example.com",
		"no_scheme":        "example.com",
		"relative_path":    "/health",
		"empty_host_http":  "http://",
		"empty_host_https": "https:///path",
		"bad_syntax":       "http://[::1",
		"space_in_host":    "http://exa mple.com",
		"garbage":          "::not a url::",
	}
	for name, u := range urls {
		t.Run(name, func(t *testing.T) {
			content := `{"resources":[{"id":"a","url":"` + u + `"}]}`
			res, err := config.LoadFile(writeConfig(t, content))
			assertFieldError(t, "REQ-F-004", res, err, 0, "url")
		})
	}
}

// TC-CFG-010
func TestLoadFile_ValidHTTPAndHTTPSURLs_Accepted(t *testing.T) {
	content := `{"resources":[
		{"id":"http","url":"http://127.0.0.1:8080/health"},
		{"id":"https","url":"https://example.com"},
		{"id":"query","url":"https://example.com/status?verbose=1"}
	]}`
	res := mustLoad(t, "REQ-F-004", content)
	if len(res) != 3 {
		t.Fatalf("[REQ-F-004] expected 3 resources, got %d", len(res))
	}
	wantURLs := []string{"http://127.0.0.1:8080/health", "https://example.com", "https://example.com/status?verbose=1"}
	for i, w := range wantURLs {
		if res[i].URL != w {
			t.Errorf("[REQ-F-004] resources[%d].URL = %q, want %q (URL must be preserved verbatim)", i, res[i].URL, w)
		}
	}
}

// ---------- REQ-F-005: дефолти 10 / 2000 / 800 ----------

// TC-CFG-011
func TestLoadFile_DefaultsApplied(t *testing.T) {
	res := mustLoad(t, "REQ-F-005", `{"resources":[{"id":"a","url":"https://example.com"}]}`)
	want := domain.Resource{ID: "a", URL: "https://example.com", IntervalSeconds: 10, TimeoutMs: 2000, WarningThresholdMs: 800}
	if len(res) != 1 || res[0] != want {
		t.Fatalf("[REQ-F-005] got %+v, want [%+v]", res, want)
	}
}

// TC-CFG-012: кожне поле отримує дефолт незалежно від інших.
func TestLoadFile_DefaultsPerField(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    domain.Resource
	}{
		{"only_interval_missing",
			`{"resources":[{"id":"a","url":"https://example.com","timeout_ms":3000,"warning_threshold_ms":1000}]}`,
			domain.Resource{ID: "a", URL: "https://example.com", IntervalSeconds: 10, TimeoutMs: 3000, WarningThresholdMs: 1000}},
		{"only_timeout_missing",
			`{"resources":[{"id":"a","url":"https://example.com","interval_seconds":5,"warning_threshold_ms":500}]}`,
			domain.Resource{ID: "a", URL: "https://example.com", IntervalSeconds: 5, TimeoutMs: 2000, WarningThresholdMs: 500}},
		{"only_warning_missing",
			`{"resources":[{"id":"a","url":"https://example.com","interval_seconds":30,"timeout_ms":5000}]}`,
			domain.Resource{ID: "a", URL: "https://example.com", IntervalSeconds: 30, TimeoutMs: 5000, WarningThresholdMs: 800}},
		{"all_explicit",
			`{"resources":[{"id":"a","url":"https://example.com","interval_seconds":1,"timeout_ms":2,"warning_threshold_ms":1}]}`,
			domain.Resource{ID: "a", URL: "https://example.com", IntervalSeconds: 1, TimeoutMs: 2, WarningThresholdMs: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := mustLoad(t, "REQ-F-005", tc.content)
			if len(res) != 1 || res[0] != tc.want {
				t.Fatalf("[REQ-F-005] got %+v, want [%+v]", res, tc.want)
			}
		})
	}
}

// TC-CFG-013: порядок ресурсів зберігається.
func TestLoadFile_MultipleResourcesPreserveOrder(t *testing.T) {
	content := `{"resources":[
		{"id":"first","url":"https://a.example.com"},
		{"id":"second","url":"https://b.example.com","interval_seconds":20}
	]}`
	res := mustLoad(t, "REQ-F-002", content)
	if len(res) != 2 || res[0].ID != "first" || res[1].ID != "second" || res[1].IntervalSeconds != 20 {
		t.Fatalf("[REQ-F-002] unexpected resources: %+v", res)
	}
}

// ---------- REQ-F-006: null, <= 0, warning >= timeout ----------

// TC-CFG-014
func TestLoadFile_NullNumericFields_ConfigError(t *testing.T) {
	for _, field := range []string{"interval_seconds", "timeout_ms", "warning_threshold_ms"} {
		t.Run(field, func(t *testing.T) {
			content := `{"resources":[{"id":"a","url":"https://example.com","` + field + `":null}]}`
			res, err := config.LoadFile(writeConfig(t, content))
			assertFieldError(t, "REQ-F-006", res, err, 0, field)
		})
	}
}

// TC-CFG-015
func TestLoadFile_NonPositiveNumericFields_ConfigError(t *testing.T) {
	for _, field := range []string{"interval_seconds", "timeout_ms", "warning_threshold_ms"} {
		for _, val := range []string{"0", "-1", "-5"} {
			t.Run(field+"="+val, func(t *testing.T) {
				content := `{"resources":[{"id":"a","url":"https://example.com","` + field + `":` + val + `}]}`
				res, err := config.LoadFile(writeConfig(t, content))
				assertFieldError(t, "REQ-F-006", res, err, 0, field)
			})
		}
	}
}

// TC-CFG-016
func TestLoadFile_WarningNotLessThanTimeout_ConfigError(t *testing.T) {
	cases := map[string]string{
		"warning_eq_timeout": `{"resources":[{"id":"a","url":"https://example.com","timeout_ms":2000,"warning_threshold_ms":2000}]}`,
		"warning_gt_timeout": `{"resources":[{"id":"a","url":"https://example.com","timeout_ms":1000,"warning_threshold_ms":1500}]}`,
		// Взаємодія з дефолтами (spec/srs.md REQ-F-005/REQ-F-006, NEG-005):
		"explicit_timeout_500_default_warning_800":   `{"resources":[{"id":"a","url":"https://example.com","timeout_ms":500}]}`,
		"explicit_timeout_800_default_warning_800":   `{"resources":[{"id":"a","url":"https://example.com","timeout_ms":800}]}`,
		"default_timeout_2000_explicit_warning_2000": `{"resources":[{"id":"a","url":"https://example.com","warning_threshold_ms":2000}]}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := config.LoadFile(writeConfig(t, content))
			assertFieldError(t, "REQ-F-006", res, err, 0, "warning_threshold_ms")
		})
	}
}

// TC-CFG-017: межа інваріанту — warning = timeout - 1 валідний.
func TestLoadFile_WarningJustBelowTimeout_Accepted(t *testing.T) {
	res := mustLoad(t, "REQ-F-006",
		`{"resources":[{"id":"a","url":"https://example.com","timeout_ms":801}]}`)
	if len(res) != 1 || res[0].TimeoutMs != 801 || res[0].WarningThresholdMs != 800 {
		t.Fatalf("[REQ-F-006] got %+v, want timeout_ms=801 warning_threshold_ms=800", res)
	}
}

// TC-CFG-018: невірні типи та нецілі значення.
func TestLoadFile_WrongTypes_ConfigError(t *testing.T) {
	cases := map[string]string{
		"timeout_as_string":   `{"resources":[{"id":"a","url":"https://example.com","timeout_ms":"2000"}]}`,
		"interval_fractional": `{"resources":[{"id":"a","url":"https://example.com","interval_seconds":1.5}]}`,
		"id_as_number":        `{"resources":[{"id":42,"url":"https://example.com"}]}`,
		"url_as_bool":         `{"resources":[{"id":"a","url":true}]}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := config.LoadFile(writeConfig(t, content))
			assertConfigError(t, "REQ-F-006", res, err)
		})
	}
}

// TC-CFG-019: невідомі поля відхиляються (additionalProperties: false, spec/openapi.yaml).
func TestLoadFile_UnknownFields_ConfigError(t *testing.T) {
	cases := map[string]string{
		"unknown_resource_field": `{"resources":[{"id":"a","url":"https://example.com","retries":3}]}`,
		"unknown_root_field":     `{"resources":[{"id":"a","url":"https://example.com"}],"database":"pg"}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := config.LoadFile(writeConfig(t, content))
			assertConfigError(t, "REQ-F-006/RISK-015", res, err)
		})
	}
}

// ---------- Parse (той самий контракт без файлової системи) ----------

// TC-CFG-020
func TestParse_ValidAndInvalid(t *testing.T) {
	res, err := config.Parse([]byte(`{"resources":[{"id":"a","url":"https://example.com"}]}`))
	if err != nil || len(res) != 1 || res[0].TimeoutMs != 2000 {
		t.Fatalf("[REQ-F-005] Parse valid: res=%+v err=%v", res, err)
	}
	res, err = config.Parse([]byte(`{"resources":[{"id":"a","url":"https://example.com","timeout_ms":0}]}`))
	assertFieldError(t, "REQ-F-006", res, err, 0, "timeout_ms")
}

// ---------- REQ-NF-006 / RISK-004: Fail-Fast без жодного HTTP-запиту ----------

// TC-CFG-021: конфігурація з валідним URL локального лічильника, але невалідним
// іншим ресурсом — LoadFile повертає ConfigError і жодного HTTP-запиту не надсилається.
func TestLoadFile_InvalidConfig_NoHTTPRequests(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	content := `{"resources":[
		{"id":"counter","url":"` + srv.URL + `"},
		{"id":"broken","url":"https://example.com","timeout_ms":1000,"warning_threshold_ms":1000}
	]}`
	res, err := config.LoadFile(writeConfig(t, content))
	assertFieldError(t, "REQ-NF-006/RISK-004", res, err, 1, "warning_threshold_ms")
	if n := hits.Load(); n != 0 {
		t.Fatalf("[REQ-NF-006] expected 0 HTTP requests during config validation, got %d", n)
	}
}

// TC-CFG-022: ConfigError реалізує errors.Is(domain.ErrConfig) та містить назву поля.
func TestConfigError_Contract(t *testing.T) {
	err := error(&config.ConfigError{Index: 0, Field: "timeout_ms", Reason: "must be > 0"})
	if !errors.Is(err, domain.ErrConfig) {
		t.Fatalf("ConfigError must unwrap to domain.ErrConfig")
	}
	if got := err.Error(); got == "" {
		t.Fatalf("ConfigError.Error() must not be empty")
	}
}
