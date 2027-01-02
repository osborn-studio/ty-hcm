// 受阻明细的锁定依据只对外给日期和业务，核准凭据、配置编号和摘要留在后端。
package directory

import (
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// arrivalLock 单把锁与本次改写相交的日期，止日不含当天，空表示一直锁定。
type arrivalLock struct {
	Business string `json:"business"`        // 被锁的办理业务
	From     string `json:"from"`            // 首个涉及日
	Until    string `json:"until,omitempty"` // 首个不涉及的日期
}

// arrivalBasis 获权核实人可读的锁定依据。
type arrivalBasis struct {
	Issue     string        `json:"issue,omitempty"`     // 受阻原因
	State     string        `json:"state,omitempty"`     // 受阻后的执行状态
	From      string        `json:"from,omitempty"`      // 本次改写首日
	Until     string        `json:"until,omitempty"`     // 首个不改写的日期
	Companies []string      `json:"companies,omitempty"` // 涉及公司
	Locks     []arrivalLock `json:"locks,omitempty"`     // 命中的锁
	Cancelled *bool         `json:"cancelled,omitempty"` // 受阻时是否有待确认的取消
}

// blockBasis 受阻证据的原文，改写止日为空表示入职没有上界。
type blockBasis struct {
	Issue     string                  `json:"issue"`     // 受阻原因
	State     string                  `json:"state"`     // 执行状态
	From      time.Time               `json:"from"`      // 改写首日
	Until     *time.Time              `json:"until"`     // 改写止日
	Companies []string                `json:"companies"` // 涉及公司
	Locks     []*ent.HcmPerPeriodLock `json:"locks"`     // 命中的锁全文
	Cancelled *bool                   `json:"cancelled"` // 是否有待确认的取消
}

// arrivalLockBasis 只保留受阻原因、期间、公司和锁期，不投影内部摘要或旧尝试。
func arrivalLockBasis(raw []byte) (string, error) {
	var source blockBasis
	if err := json.Unmarshal(raw, &source); err != nil {
		return "", ErrConflict
	}
	basis := arrivalBasis{Issue: source.Issue, State: source.State, From: source.From.Format(time.DateOnly),
		Until: lastDay(source.Until), Companies: source.Companies, Locks: source.locks(), Cancelled: source.Cancelled}
	// 重新编码为稳定 JSON 文本供受权回读。
	out, err := json.Marshal(basis)
	if err != nil {
		return "", ErrConflict
	}
	return string(out), nil
}

// locks 锁期超出本次改写的部分不算涉及日期，起点较早的从改写首日算起。
func (b blockBasis) locks() []arrivalLock {
	out := make([]arrivalLock, 0, len(b.Locks))
	for _, row := range b.Locks {
		from, until := row.ValidFrom, row.ValidUntil
		if from.Before(b.From) {
			from = b.From
		}
		// 锁没有止日或晚于改写止日时，以改写止日为准。
		if b.Until != nil && (until == nil || until.After(*b.Until)) {
			until = b.Until
		}
		out = append(out, arrivalLock{Business: row.BusinessCode, From: from.Format(time.DateOnly), Until: lastDay(until)})
	}
	return out
}

// lastDay 没有止日时返回空串，有止日时只给日期。
func lastDay(until *time.Time) string {
	if until == nil {
		return ""
	}
	return until.Format(time.DateOnly)
}
