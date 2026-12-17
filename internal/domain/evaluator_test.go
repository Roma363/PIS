package domain_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Roma363/gouptime-pis/internal/domain"
)

// Незалежний тестовий oracle (RISK-008, RISK-009): очікування задані явними
// прикладами з SRS, а не формулою, що дублює реалізацію.
//
// REQ-F-010: [200,400) && latency <= warning            -> UP
// REQ-F-011: [200,400) && warning < latency <= timeout  -> DEGRADED
// REQ-F-012: network error / timeout / latency > timeout / code >= 400 -> DOWN
// RISK-001: межі 800 / 801 / 2000 / 2001.

const (
	warn    = domain.DefaultWarningThresholdMs // 800
	timeout = domain.DefaultTimeoutMs          // 2000
)

var errNetwork = errors.New("dial tcp 127.0.0.1:1: connect: connection refused")
var errTimeout = errors.New("context deadline exceeded (Client.Timeout exceeded while awaiting headers)")
var errRedirect = errors.New("stopped after 3 redirects")

type evalCase struct {
	id       string
	req      string
	code     int
	latency  int64
	warning  int
	timeout  int
	err      error
	expected domain.AvailabilityStatus
}

func runEvalCases(t *testing.T, cases []evalCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			got := domain.EvaluateStatus(tc.code, tc.latency, tc.warning, tc.timeout, tc.err)
			if got != tc.expected {
				t.Fatalf("[%s] EvaluateStatus(code=%d, latency=%d, warning=%d, timeout=%d, err=%v) = %q, want %q",
					tc.req, tc.code, tc.latency, tc.warning, tc.timeout, tc.err, got, tc.expected)
			}
		})
	}
}

// TC-DOM-001: межі затримки (RISK-001, REQ-F-010, REQ-F-011, REQ-F-012).
func TestEvaluateStatus_LatencyBoundaries(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"latency_0_UP", "REQ-F-010", 200, 0, warn, timeout, nil, domain.StatusUp},
		{"latency_eq_warning_800_UP", "REQ-F-010", 200, 800, warn, timeout, nil, domain.StatusUp},
		{"latency_warning_plus_1_801_DEGRADED", "REQ-F-011", 200, 801, warn, timeout, nil, domain.StatusDegraded},
		{"latency_eq_timeout_2000_DEGRADED", "REQ-F-011", 200, 2000, warn, timeout, nil, domain.StatusDegraded},
		{"latency_timeout_plus_1_2001_DOWN", "REQ-F-012", 200, 2001, warn, timeout, nil, domain.StatusDown},
		{"latency_far_above_timeout_DOWN", "REQ-F-012", 200, 60000, warn, timeout, nil, domain.StatusDown},
	})
}

// TC-DOM-002: межі HTTP-коду [200,400) (REQ-F-010, REQ-F-012, RISK-008).
func TestEvaluateStatus_HTTPCodeBoundaries(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"code_199_DOWN", "REQ-F-012", 199, 100, warn, timeout, nil, domain.StatusDown},
		{"code_200_UP", "REQ-F-010", 200, 100, warn, timeout, nil, domain.StatusUp},
		{"code_204_UP", "REQ-F-010", 204, 100, warn, timeout, nil, domain.StatusUp},
		{"code_304_final_UP", "REQ-F-010", 304, 100, warn, timeout, nil, domain.StatusUp},
		{"code_399_UP", "REQ-F-010", 399, 100, warn, timeout, nil, domain.StatusUp},
		{"code_399_slow_DEGRADED", "REQ-F-011", 399, 801, warn, timeout, nil, domain.StatusDegraded},
		{"code_400_DOWN", "REQ-F-012", 400, 100, warn, timeout, nil, domain.StatusDown},
		{"code_404_DOWN", "REQ-F-012", 404, 100, warn, timeout, nil, domain.StatusDown},
		{"code_500_DOWN", "REQ-F-012", 500, 100, warn, timeout, nil, domain.StatusDown},
		{"code_503_slow_DOWN_not_DEGRADED", "REQ-F-012", 503, 1200, warn, timeout, nil, domain.StatusDown},
		{"code_100_DOWN", "REQ-F-012", 100, 100, warn, timeout, nil, domain.StatusDown},
	})
}

// TC-DOM-003: помилки без HTTP-відповіді (REQ-F-012, BDD-003).
func TestEvaluateStatus_ErrorsAreDown(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"network_error_code_0_DOWN", "REQ-F-012", 0, 5, warn, timeout, errNetwork, domain.StatusDown},
		{"timeout_error_code_0_DOWN", "REQ-F-012/BDD-003", 0, 2000, warn, timeout, errTimeout, domain.StatusDown},
		{"redirect_limit_error_code_0_DOWN", "REQ-F-008/BDD-003", 0, 50, warn, timeout, errRedirect, domain.StatusDown},
		{"error_dominates_over_200_fast", "REQ-F-012", 200, 10, warn, timeout, errNetwork, domain.StatusDown},
		{"code_0_without_error_DOWN", "REQ-F-012", 0, 10, warn, timeout, nil, domain.StatusDown},
	})
}

// TC-DOM-004: BDD-001 / BDD-002 / BDD-003 як доменні приклади.
func TestEvaluateStatus_BDDScenarios(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"BDD-001_200_650ms_UP", "BDD-001", 200, 650, 800, 2000, nil, domain.StatusUp},
		{"BDD-002_final_200_1200ms_DEGRADED", "BDD-002", 200, 1200, 800, 2000, nil, domain.StatusDegraded},
		{"BDD-003_timeout_DOWN", "BDD-003", 0, 2000, 800, 2000, errTimeout, domain.StatusDown},
		{"BDD-003_redirect_error_DOWN", "BDD-003", 0, 30, 800, 2000, errRedirect, domain.StatusDown},
	})
}

// TC-DOM-005: класифікація використовує пороги ресурсу, а не захардкоджені дефолти (RISK-009).
func TestEvaluateStatus_UsesResourceThresholds(t *testing.T) {
	runEvalCases(t, []evalCase{
		{"custom_eq_warning_100_UP", "REQ-F-010", 200, 100, 100, 300, nil, domain.StatusUp},
		{"custom_warning_plus_1_DEGRADED", "REQ-F-011", 200, 101, 100, 300, nil, domain.StatusDegraded},
		{"custom_eq_timeout_300_DEGRADED", "REQ-F-011", 200, 300, 100, 300, nil, domain.StatusDegraded},
		{"custom_timeout_plus_1_DOWN", "REQ-F-012", 200, 301, 100, 300, nil, domain.StatusDown},
		{"big_thresholds_1500_UP", "REQ-F-010", 200, 1500, 5000, 10000, nil, domain.StatusUp},
	})
}

// TC-DOM-006: статус завжди належить стабільній множині (REQ-NF-007).
func TestEvaluateStatus_AlwaysInStableSet(t *testing.T) {
	allowed := map[domain.AvailabilityStatus]bool{
		domain.StatusUp: true, domain.StatusDegraded: true, domain.StatusDown: true,
	}
	codes := []int{0, 100, 199, 200, 301, 399, 400, 404, 500, 599}
	latencies := []int64{0, 799, 800, 801, 1999, 2000, 2001}
	errs := []error{nil, errNetwork}
	for _, c := range codes {
		for _, l := range latencies {
			for _, e := range errs {
				got := domain.EvaluateStatus(c, l, warn, timeout, e)
				if !allowed[got] {
					t.Fatalf("[REQ-NF-007] EvaluateStatus(code=%d, latency=%d, err=%v) = %q, want one of UP/DEGRADED/DOWN", c, l, e, got)
				}
			}
		}
	}
}

// TC-DOM-007: константи SRS (REQ-F-005, REQ-F-008, REQ-NF-007) — захист від регресії значень.
func TestDomainConstants(t *testing.T) {
	checks := []struct {
		name      string
		got, want string
	}{
		{"StatusUp", string(domain.StatusUp), "UP"},
		{"StatusDegraded", string(domain.StatusDegraded), "DEGRADED"},
		{"StatusDown", string(domain.StatusDown), "DOWN"},
		{"DefaultIntervalSeconds", fmt.Sprint(domain.DefaultIntervalSeconds), "10"},
		{"DefaultTimeoutMs", fmt.Sprint(domain.DefaultTimeoutMs), "2000"},
		{"DefaultWarningThresholdMs", fmt.Sprint(domain.DefaultWarningThresholdMs), "800"},
		{"MaxRedirects", fmt.Sprint(domain.MaxRedirects), "3"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %s, want %s", c.name, c.got, c.want)
		}
	}
}

// TC-DOM-ADD-001 (REQ-ADD-001, REQ-ADD-002, REQ-NF-007, AC-ADD-002.1):
// Регістрозалежний парсинг AvailabilityStatus приймає виключно {"UP", "DEGRADED", "DOWN"}
// і відхиляє порожні рядки, нижній/змішаний регістр, пробіли, "PENDING" та комбіновані значення.
func TestParseAvailabilityStatus_CaseSensitiveStableSet(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		want     domain.AvailabilityStatus
		wantBool bool
	}{
		{"valid_UP", "UP", domain.StatusUp, true},
		{"valid_DEGRADED", "DEGRADED", domain.StatusDegraded, true},
		{"valid_DOWN", "DOWN", domain.StatusDown, true},
		{"empty", "", "", false},
		{"lowercase_up", "up", "", false},
		{"mixed_case_Up", "Up", "", false},
		{"lowercase_degraded", "degraded", "", false},
		{"lowercase_down", "down", "", false},
		{"leading_space", " UP", "", false},
		{"trailing_space", "UP ", "", false},
		{"pending_not_in_enum", "PENDING", "", false},
		{"unknown_value", "UNKNOWN", "", false},
		{"comma_separated", "UP,DOWN", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := domain.ParseAvailabilityStatus(tc.input)
			if ok != tc.wantBool || got != tc.want {
				t.Fatalf("[REQ-ADD-001/REQ-ADD-002/REQ-NF-007] ParseAvailabilityStatus(%q) = (%q, %v), want (%q, %v)",
					tc.input, got, ok, tc.want, tc.wantBool)
			}
		})
	}
}
