package domain

// EvaluateStatus — чиста функція класифікації стану доступності
// (REQ-F-010, REQ-F-011, REQ-F-012, REQ-NF-007, REQ-NF-008).
//
// Параметри:
//   - httpCode — код кінцевої відповіді (FinalResponse) або 0, якщо відповіді немає;
//   - latencyMs — виміряна затримка в мілісекундах;
//   - warningThresholdMs, timeoutMs — пороги ресурсу;
//   - checkErr — мережева помилка / тайм-аут / помилка редиректу (nil, якщо відповідь отримано).
//
// TDD RED stub: бізнес-логіку буде реалізовано після HUMAN TEST-GATE (TASK-006/TASK-008).
func EvaluateStatus(httpCode int, latencyMs int64, warningThresholdMs, timeoutMs int, checkErr error) AvailabilityStatus {
	_, _, _, _, _ = httpCode, latencyMs, warningThresholdMs, timeoutMs, checkErr
	return ""
}
