// 调店与跨雇主转移只核对已加载的雇佣行，不修改输入或访问数据库。
package perstore

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TransferJobs 描述一次同雇主调动或跨雇主转移。
type TransferJobs struct {
	Tenant int64  // 企业标识
	Person int64  // 自然人标识
	Job    int64  // 原雇佣标识
	From   string // 原雇主键
	To     string // 接收雇主键
	Day    string // 新关系首个生效公历日
}

// Check 核对原雇佣和接收方是否允许在生效日转移。
func (q TransferJobs) Check(rows []*ent.HcmPerEmployment) error {
	// 非法请求不得参与任何雇佣判定。
	if !q.valid() {
		return roles.ErrInvalid
	}
	day, _ := time.Parse("2006-01-02", q.Day)
	// 缺失、重复或已关闭的原雇佣均按冲突处理。
	if !q.sourceOpen(rows, day) {
		return roles.ErrConflict
	}
	// 同雇主调动不新增关系，跨雇主转移才核对接收方占用。
	if q.From != q.To && q.receiverConflict(rows, day) {
		return roles.ErrConflict
	}
	return nil
}

// receiverConflict 核对同人在接收雇主下的在职或未来预约关系。
func (q TransferJobs) receiverConflict(rows []*ent.HcmPerEmployment, day time.Time) bool {
	// 截止日在生效日或更早的关系不占接收方名额。
	for _, row := range rows {
		sameReceiver := row.TenantID == q.Tenant && row.PersonID == q.Person && row.EmployerKey == q.To
		if sameReceiver && (row.ValidUntil == nil || row.ValidUntil.After(day)) {
			return true
		}
	}
	return false
}

// sourceOpen 在同企业同人中寻找唯一且开放的原雇佣。
func (q TransferJobs) sourceOpen(rows []*ent.HcmPerEmployment, day time.Time) bool {
	var source *ent.HcmPerEmployment
	// 只筛选目标身份，空行使整份快照不可信。
	for _, row := range rows {
		if row == nil {
			return false
		}
		if row.TenantID != q.Tenant || row.PersonID != q.Person || row.ID != q.Job {
			continue
		}
		// 同号重复即使资料相同也禁止采用。
		if source != nil {
			return false
		}
		source = row
	}
	return source != nil && source.EmployerKey == q.From && !source.ValidFrom.IsZero() &&
		source.ValidFrom.Before(day) && source.ValidUntil == nil && source.ExitRef == nil
}

// valid 校验正数标识、规范化雇主键和严格公历日。
func (q TransferJobs) valid() bool {
	_, err := per.BusinessPeriod(q.Day, q.Day)
	return err == nil && q.Tenant > 0 && q.Person > 0 && q.Job > 0 && keys(q.From, q.To)
}
