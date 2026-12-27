// 离职核权所用的首个失效日与原批准的冻结数据分开。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"time"
)

// useExitDate 对原单使用锁内生效安排，对旧确认回查使用确认凭证中的原代。
func (t *approvalTicket) useExitDate(cut *ent.HcmPerExitCurrent) {
	t.exitDate = cut.LastDay.AddDate(0, 0, 1).Format(time.DateOnly)
}

// approvalDate 关联单按自己的提交日核审批人，原安排及原经办另按生效日核验。
func (t *approvalTicket) approvalDate() string {
	if t.exitDate != "" {
		return t.exitDate
	}
	return t.body.Data.GetArrivalDate()
}
