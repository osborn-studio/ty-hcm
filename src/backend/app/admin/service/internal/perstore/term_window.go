// 雇佣属性区间判定只读取已加载行，不修改输入或访问数据库。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// TermWindow 描述一次雇佣属性在指定生效日的接续请求。
type TermWindow struct {
	Tenant     int64  // 企业标识
	Employment int64  // 雇佣标识
	Axis       string // 状态、职级或待遇依据轴
	Value      string // 新状态或受控版本号
	Day        string // 新段首个生效公历日
}

// Previous 返回生效日之前唯一开放的同轴属性行。
func (w TermWindow) Previous(rows []*ent.HcmPerTerm) (*ent.HcmPerTerm, error) {
	if !w.valid() {
		return nil, roles.ErrInvalid
	}
	return w.chain(rows)
}

// PendingPay 只检查交接日是否有冲突，不虚构新待遇版本。
func (w TermWindow) PendingPay(rows []*ent.HcmPerTerm) (*ent.HcmPerTerm, error) {
	_, err := per.BusinessPeriod(w.Day, w.Day)
	if err != nil || w.Tenant < 1 || w.Employment < 1 || w.Axis != "PAY_BASIS" || w.Value != "" {
		return nil, roles.ErrInvalid
	}
	return w.chain(rows)
}

// chain 筛选同一企业同一雇佣，忽略已被合法替换的历史。
func (w TermWindow) chain(rows []*ent.HcmPerTerm) (*ent.HcmPerTerm, error) {
	var history []*ent.HcmPerTerm
	for _, r := range rows {
		if r == nil {
			return nil, roles.ErrConflict
		}
		if r.TenantID == w.Tenant && r.EmploymentID == w.Employment && r.Axis == w.Axis && r.ReplacedBy == nil {
			history = append(history, r)
		}
	}
	// 创建局部切片，保留调用者原顺序。
	slices.SortFunc(history, func(a, b *ent.HcmPerTerm) int { return a.ValidFrom.Compare(b.ValidFrom) })
	if len(history) == 0 && w.Axis != "STATUS" {
		return nil, nil
	}
	return w.tail(history)
}

// valid 只支持核准的三个独立属性轴。
func (w TermWindow) valid() bool {
	if _, err := per.BusinessPeriod(w.Day, w.Day); err != nil || w.Tenant < 1 || w.Employment < 1 {
		return false
	}
	if w.Axis == "STATUS" {
		return w.Value == "REGULAR"
	}
	return (w.Axis == "GRADE" || w.Axis == "PAY_BASIS") && per.TermReference(w.Value)
}

// tail 不允许覆盖同日起点、后续预约、交叉或断档的历史。
func (w TermWindow) tail(rows []*ent.HcmPerTerm) (*ent.HcmPerTerm, error) {
	var last *ent.HcmPerTerm
	for _, r := range rows {
		if r.ValidFrom.IsZero() || r.ValidFrom.Format("2006-01-02") >= w.Day {
			return nil, roles.ErrConflict
		}
		if last != nil && (last.ValidUntil == nil || !last.ValidUntil.Equal(r.ValidFrom) || !last.ValidFrom.Before(r.ValidFrom)) {
			return nil, roles.ErrConflict
		}
		last = r
	}
	// 只能接续此前的开放区间，试用转正必须有明确试用状态。
	if last == nil || last.ValidUntil != nil || last.ValueKey == w.Value || w.Axis == "STATUS" && last.ValueKey != "PROBATION" {
		return nil, roles.ErrConflict
	}
	return last, nil
}
