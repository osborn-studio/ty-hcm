// 过期仅触发结果核验，不能代替核准重新办理。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// BatchLease 仅受信的持久回执和原始任务核对结果可决定是否续办。
func BatchLease(state string, until *time.Time, now time.Time, evidence string) (string, error) {
	if now.IsZero() {
		return "", roles.ErrConflict
	}
	if state == "CHECKING" || state == "PROCESSING" {
		return leasedBatch(until, now, evidence)
	}
	// 非执行阶段不能附带旧任务的租约或办理证据。
	if until != nil || evidence != "" {
		return "", roles.ErrConflict
	}
	switch state {
	case "RECEIVED":
		return "START", nil
	case "WAITING", "COMPLETED", "FAILED", "EXPIRED":
		return "READ", nil
	}
	return "", roles.ErrConflict
}

// leasedBatch 含到期边界，未知结果只能继续回查。
func leasedBatch(until *time.Time, now time.Time, evidence string) (string, error) {
	if until == nil || until.IsZero() {
		return "", roles.ErrConflict
	}
	if until.After(now) {
		return "BUSY", nil
	}
	// 仅确认未受理时才允许续办。
	switch evidence {
	case "", "UNKNOWN":
		return "VERIFY", nil
	case "APPLIED":
		return "ADOPT", nil
	case "VERIFIED_EMPTY":
		return "RESUME", nil
	}
	return "", roles.ErrConflict
}
