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

// ImportLease 新版按原始上传截止及同一批次的持久租约决定是否核查。
type ImportLease struct {
	State string     // 批次状态
	Until *time.Time // 本次领取的截止
	First time.Time  // 上传根首次接收
}

// Decide 仅过期执行中的人组需要回查原命令。终态不推断组内已采用。
func (b ImportLease) Decide(now time.Time, a ImportAttempt, r ImportReceipt) (string, error) {
	action, err := BatchLease(b.State, b.Until, now, "")
	if err != nil || b.First.IsZero() || now.Before(b.First) || !a.valid() {
		return "", roles.ErrConflict
	}
	// 尚未领取也须遵守原上传截止。
	if action == "START" && !now.Before(b.First.Add(24*time.Hour)) {
		return "READ", nil
	}
	if action != "VERIFY" || b.State != "PROCESSING" {
		return action, nil
	}
	return b.confirm(now, a, r)
}

// confirm 未回查、原命令未决不能续办。
func (b ImportLease) confirm(now time.Time, a ImportAttempt, r ImportReceipt) (string, error) {
	if r.State == "" || r.State == "UNKNOWN" {
		return "VERIFY", nil
	}
	if r.State == "VERIFIED_EMPTY" {
		return b.resume(now, a, r)
	}
	if err := a.Match(r); err != nil {
		return "", err
	}
	return "ADOPT", nil
}

// resume 明确未受理且无部分结果才能续办，原上传过期后只能回读。
func (b ImportLease) resume(now time.Time, a ImportAttempt, r ImportReceipt) (string, error) {
	if r.Ref != a.Ref || r.Case != 0 || r.Revision != 0 || len(r.Lines) != 0 {
		return "", roles.ErrConflict
	}
	if !now.Before(b.First.Add(24 * time.Hour)) {
		return "READ", nil
	}
	return BatchLease(b.State, b.Until, now, r.State)
}
