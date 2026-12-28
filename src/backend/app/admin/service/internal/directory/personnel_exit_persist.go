// 离职生效与交接登记共用受理、事务和审计。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// persistExit 离职只结束目标雇佣，无接收单位，也不替下游付款。
func (x *transferChange) persistExit(log *changeBatch) error {
	if err := x.closeOriginal(log); err != nil {
		return err
	}
	if err := x.endJob(log); err != nil {
		return err
	}
	// 权限清退失败时任职和工号必须一并回滚。
	if x.access != nil {
		if err := x.access.clearAccess(log); err != nil {
			return err
		}
	}
	return x.saveHandoffs(log)
}

// saveHandoffs 一份清单只按原项目与补差分两批入库。
func (x *transferChange) saveHandoffs(log *changeBatch) error {
	return x.saveExitItems(log, nil)
}

// saveExitItems 已有关联的真实日件只查询原投递。
func (x *transferChange) saveExitItems(log *changeBatch, uses []exitItemUse) error {
	prior := map[int64]int64{}
	// 先批量登记单发等原项目，再按回写主键登记补差。
	if err := x.exitBatch(log, prior, uses, false); err != nil {
		return err
	}
	if err := x.exitBatch(log, prior, uses, true); err != nil {
		return err
	}
	return x.Tx.HcmPerChange.CreateBulk(log.changes...).Exec(x.ctx)
}

// exitBatch 无适用交接时仅留审批依据，不生成空指令。
func (x *transferChange) exitBatch(log *changeBatch, prior map[int64]int64, uses []exitItemUse, adjust bool) error {
	var rows []*ent.HcmPerHandoffCreate
	var numbers []int64
	for i, v := range x.proof.Items {
		if i < len(uses) && uses[i].covered() {
			continue
		}
		if (v.Kind == "ADJUST") != adjust || v.State == "NOT_APPLICABLE" {
			continue
		}
		n := int64(i + 1)
		r := x.exitBuilder(n)
		if adjust {
			// 只引用同次回写的原项。
			if prior[v.Prior] == 0 {
				return ErrConflict
			}
			r.SetPriorID(prior[v.Prior])
		}
		rows, numbers = append(rows, r), append(numbers, n)
	}
	return x.saveExitRows(log, prior, rows, numbers)
}

// exitBuilder 交接内容只取批准原单。
func (x *transferChange) exitBuilder(n int64) *ent.HcmPerHandoffCreate {
	v := x.proof.Items[n-1]
	r := x.Tx.HcmPerHandoff.Create().SetTenantID(x.q.Tenant).SetBookID(x.q.Book).SetRevisionID(x.row.ID).
		SetEmploymentID(x.job.ID).SetKind(v.Kind).SetSourceItem(v.Item).SetPeriodKey(v.Period).
		SetOwnerKey(v.Owner).SetInstructionKey(x.exitInstruction(n)).SetState(v.State).SetPayloadRef(v.Proof)
	if v.Receipt != "" {
		r.SetReceiptRef(v.Receipt)
	}
	return r
}

// saveExitRows 不按请求伪造数据库编号。回写与原指令错位则整体回滚。
func (x *transferChange) saveExitRows(log *changeBatch, prior map[int64]int64, rows []*ent.HcmPerHandoffCreate, numbers []int64) error {
	if len(rows) == 0 {
		return nil
	}
	saved, err := x.Tx.HcmPerHandoff.CreateBulk(rows...).Save(x.ctx)
	if err != nil {
		return err
	}
	if len(saved) != len(rows) {
		return ErrConflict
	}
	// 按稳定指令核对回写顺序。
	for i, r := range saved {
		if r.InstructionKey != x.exitInstruction(numbers[i]) {
			return ErrConflict
		}
		prior[numbers[i]] = r.ID
		log.add("HANDOFF", r.ID, 1)
	}
	return nil
}
