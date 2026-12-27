// 离职交接与复聘只核验已加载实体，不修改输入或访问外部服务。
package perstore

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exitItemKey 标识同一离职清单中的唯一来源项目及期间。
type exitItemKey struct {
	kind   string // 交接对象类型
	source string // 来源项目
	period string // 业务期间
}

// CheckExitItems 校验交接来源、单发回执及补差原项，其他类型和状态由外层处理。
func CheckExitItems(items []*ent.HcmPerHandoff) error {
	// 先建立已确认单发索引，同时完成清单内防重。
	paid, err := indexExitPaid(items)
	if err != nil {
		return err
	}
	// 补差只能关联本清单中同来源同期间的已确认单发。
	return checkExitAdjustments(items, paid)
}

// indexExitPaid 检查清单基础约束并收集已确认单发。
func indexExitPaid(items []*ent.HcmPerHandoff) (map[int64]*ent.HcmPerHandoff, error) {
	paid := make(map[int64]*ent.HcmPerHandoff)
	seen, receipts := make(map[exitItemKey]bool), make(map[string]bool)
	if len(items) == 0 {
		return nil, roles.ErrConflict
	}
	// 每项均须保留来源，三元组及已确认回执不可重复。
	for _, item := range items {
		if item == nil || item.SourceItem == "" || item.PeriodKey == "" {
			return nil, roles.ErrConflict
		}
		key := exitItemKey{kind: item.Kind, source: item.SourceItem, period: item.PeriodKey}
		if seen[key] || !recordExitPaid(item, paid, receipts) {
			return nil, roles.ErrConflict
		}
		seen[key] = true
	}
	return paid, nil
}

// recordExitPaid 核验并登记一笔单发，其他类型无需处理回执。
func recordExitPaid(item *ent.HcmPerHandoff, paid map[int64]*ent.HcmPerHandoff, receipts map[string]bool) bool {
	if item.Kind != "PAID" {
		return true
	}
	// 单发必须有明确确认状态和非空回执。
	if item.State != "CONFIRMED" || item.ReceiptRef == nil || *item.ReceiptRef == "" {
		return false
	}
	if receipts[*item.ReceiptRef] || paid[item.ID] != nil {
		return false
	}
	receipts[*item.ReceiptRef], paid[item.ID] = true, item
	return true
}

// checkExitAdjustments 核对所有补差的正数原项标识和完整来源链。
func checkExitAdjustments(items []*ent.HcmPerHandoff, paid map[int64]*ent.HcmPerHandoff) error {
	for _, item := range items {
		if item.Kind != "ADJUST" {
			continue
		}
		// 原项必须存在于本清单，不接受跨来源、跨期间或未确认单发。
		if item.PriorID == nil || *item.PriorID <= 0 {
			return roles.ErrConflict
		}
		prior := paid[*item.PriorID]
		if prior == nil || prior.SourceItem != item.SourceItem || prior.PeriodKey != item.PeriodKey {
			return roles.ErrConflict
		}
	}
	return nil
}

// CheckRehire 核验同一人已锁定雇佣快照是否允许在目标公司复聘。
func CheckRehire(rows []*ent.HcmPerEmployment, company string, day time.Time) error {
	// 公司键、复聘日及完整快照均须满足复聘边界。
	if company == "" || !validRehireDay(day) || !rehireAllowed(rows, company, day) {
		return roles.ErrConflict
	}
	return nil
}

// rehireAllowed 检查同一人的全部雇佣并寻找目标公司的已离职关系。
func rehireAllowed(rows []*ent.HcmPerEmployment, company string, day time.Time) bool {
	exited, person := false, int64(0)
	// 空行、混用人员或非法期间都会使整份锁定快照不可信。
	for i, row := range rows {
		if !validRehireRow(row) || i > 0 && row.PersonID != person {
			return false
		}
		person = row.PersonID
		if row.EmployerKey != company {
			continue
		}
		// 目标公司存在未截止或复聘日后才截止的关系时不得复聘。
		if row.ValidUntil == nil || row.ValidUntil.After(day) {
			return false
		}
		exited = exited || hasExitReference(row)
	}
	return exited
}

// validRehireDay 拒绝零时刻和非正年份日期。
func validRehireDay(day time.Time) bool {
	return !day.IsZero() && day.Year() > 0
}

// validRehireRow 核对非空人员行、有效起点及严格为正的有限期间。
func validRehireRow(row *ent.HcmPerEmployment) bool {
	if row == nil || row.PersonID <= 0 || !validRehireDay(row.ValidFrom) {
		return false
	}
	// 开放雇佣没有截止日，有限雇佣则须晚于起点且日期有效。
	if row.ValidUntil == nil {
		return true
	}
	return validRehireDay(*row.ValidUntil) && row.ValidFrom.Before(*row.ValidUntil)
}

// hasExitReference 判断已截止关系是否具有明确离职原单。
func hasExitReference(row *ent.HcmPerEmployment) bool {
	return row.ExitRef != nil && *row.ExitRef != ""
}

// DeliveryLine 逐日指令冻结的目标、来源和版本，逐项回执必须完整复述。
type DeliveryLine struct {
	Target      string // 下游受控目标
	Instruction string // 原指令号
	Source      string // 原事项号
	Digest      string // 交接依据摘要
	Edition     int64  // 逐日版次
	Period      string // 本地日或无期间标识
}

// DeliveryAction 原租约超时只能查原指令，待查和人工件不能自行转发。
func DeliveryAction(state string, authorized, queryable, deduplicates bool) (string, error) {
	switch state {
	case "PENDING", "SENDING", "CHECKING", "MANUAL":
		if !authorized || !queryable || !deduplicates {
			return "MANUAL", nil
		}
		if state == "PENDING" {
			return "SEND", nil
		}
		return "CHECK", nil
	default:
		return "", roles.ErrConflict
	}
}

// DeliveryReceipt 同批回包须由适配层拆为逐项结果后核对。
type DeliveryReceipt struct {
	Line          DeliveryLine // 回包所指的原指令
	Attempt       int32        // 对应发送代
	AttemptClosed bool         // 已有原尝试关闭凭据
	Result        string       // 实收结果或待查状态
	Key           string       // 逐项回执键
	Ref           string       // 下游受控证明
}

// Decision 超时只回查，旧尝试必须已关闭且由查询确认未收。
func (r DeliveryReceipt) Decision(action string) string {
	switch r.Result {
	case "TIMEOUT", "UNKNOWN":
		return "CHECK"
	case "NOT_RECEIVED":
		if action == "CHECK" && r.AttemptClosed && FollowupRef(r.Key) && FollowupRef(r.Ref) {
			return "RETRY"
		}
		return "CHECK"
	case "CLOSED", "REJECTED", "ACCEPTED":
		// 最终回执不接受空来源，也不能凭从未发过的请求结清。
		if r.Attempt > 0 && FollowupRef(r.Key) && FollowupRef(r.Ref) {
			return r.Result
		}
	}
	return "MANUAL"
}
