// 同一工作沿用原截止、停权代次和已实际执行的收权事实。
package directory

import (
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	l "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
)

// inheritExitCut 先条件关闭原截止，再以新提交人开立唯一有效修订。
func (t *approvalTicket) inheritExitCut(cmd *ent.HcmCommand, old *ent.HcmPerExitCurrent) error {
	if old.CutKey == nil || old.LastDay.Format(time.DateOnly) != t.body.Term.Last {
		return ErrConflict
	}
	err := t.Tx.HcmPerExitCurrent.UpdateOne(old).Where(c.Version(old.Version), c.State("PENDING"), c.ClosedAtIsNil()).
		SetState("REPLACED").SetClosedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
	if err != nil {
		return err
	}
	// 实际收权可能早于本次办理，不能再次生成回执。
	next, err := t.Tx.HcmPerExitCurrent.Create().SetTenantID(old.TenantID).SetBookID(old.BookID).SetEmploymentID(old.EmploymentID).
		SetPriorID(old.ID).SetRevisionID(t.row.ID).SetApprovalID(t.row.ID).SetSubmitBindingID(t.Value.Submitter.BindingID).
		SetLastDay(old.LastDay).SetState("PENDING").SetCutoffEpoch(old.CutoffEpoch).SetCutKey(*old.CutKey).SetNillableCutAt(old.CutAt).Save(t.ctx)
	if err != nil || old.CutAt != nil {
		return err
	}
	return t.inheritIntent(cmd, old, next)
}

// inheritIntent 未投递的意图只转当前指针，原指令键和计划时刻不变。尝试未清、租约中或已有回执都须先核实。
func (t *approvalTicket) inheritIntent(cmd *ent.HcmCommand, old, next *ent.HcmPerExitCurrent) error {
	due := t.execution.DueAt
	n, err := t.Tx.HcmPerDelivery.Update().Where(l.TenantID(old.TenantID), l.BookID(old.BookID), l.Kind("EXIT_CUT"), l.RevisionID(old.RevisionID),
		l.InstructionKey(*old.CutKey), l.TargetRef(fmt.Sprint(old.EmploymentID)), l.State("PENDING"), l.Attempt(0), l.NextAt(due),
		l.ReceiptKeyIsNil(), l.ReceiptRefIsNil(), l.LeaseUntilIsNil(), l.PayloadDigest(exitIntentDigest(old, due))).
		SetRevisionID(next.RevisionID).SetCommandID(cmd.ID).SetPayloadDigest(exitIntentDigest(next, due)).SetUpdatedAt(t.Now).AddVersion(1).Save(t.ctx)
	if err == nil && n != 1 {
		return ErrConflict
	}
	return err
}

// exitIntentDigest 同一投递键和同一时刻，载荷随在用修订重新校验。
func exitIntentDigest(cut *ent.HcmPerExitCurrent, due time.Time) string {
	return orgDigest(cut.ID, cut.EmploymentID, cut.RevisionID, cut.CutoffEpoch, cut.LastDay.Format(time.DateOnly), due.UTC(), cut.CutKey)
}
