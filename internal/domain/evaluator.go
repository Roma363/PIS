package domain

// EvaluateStatus — чиста детермінована функція класифікації стану доступності
// без побічних ефектів і без аналізу тіла відповіді
// (REQ-F-010, REQ-F-011, REQ-F-012, REQ-NF-007, REQ-NF-008).
//
// Параметри:
//   - httpCode — код кінцевої HTTP-відповіді (FinalResponse) або 0, якщо відповіді немає;
//   - latencyMs — виміряна затримка перевірки в мілісекундах;
//   - warningThresholdMs, timeoutMs — налаштовані пороги ресурсу (warningThresholdMs < timeoutMs);
//   - checkErr — мережева помилка, тайм-аут або помилка редиректу (nil, якщо відповідь отримано).
//
// Граничні правила класифікації:
//   - StatusDown: checkErr != nil, або httpCode < 200, або httpCode >= 400, або latencyMs > timeoutMs;
//   - StatusDegraded: checkErr == nil, 200 <= httpCode < 400 та warningThresholdMs < latencyMs <= timeoutMs;
//   - StatusUp: checkErr == nil, 200 <= httpCode < 400 та latencyMs <= warningThresholdMs.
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
