package domain

// EvaluateStatus — чиста функція класифікації стану доступності
// (REQ-F-010, REQ-F-011, REQ-F-012, REQ-NF-007, REQ-NF-008).
//
// Параметри:
//   - httpCode — код кінцевої відповіді (FinalResponse) або 0, якщо відповіді немає;
//   - latencyMs — виміряна затримка в мілісекундах;
//   - warningThresholdMs, timeoutMs — пороги ресурсу;
//   - checkErr — мережева помилка / тайм-аут / помилка редиректу (nil, якщо відповідь отримано).
func EvaluateStatus(httpCode int, latencyMs int64, warningThresholdMs, timeoutMs int, checkErr error) AvailabilityStatus {
	if checkErr != nil {
		return StatusDown
	}
	if httpCode < 200 || httpCode >= 400 {
		return StatusDown
	}
	if latencyMs > int64(timeoutMs) {
		return StatusDown
	}
	if latencyMs > int64(warningThresholdMs) {
		return StatusDegraded
	}
	return StatusUp
}
