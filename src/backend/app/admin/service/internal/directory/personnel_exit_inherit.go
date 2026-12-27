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
	if err := t.replaceExitCut(old); err != nil {
		return err
	}
	next, err := t.createInheritedCut(old, inheritedCutKey(t.row.ID, old))
	if err != nil || old.CutAt != nil {
		return err
	}
	if old.CutoffEpoch > 1 {
		return t.reuseIntent(cmd, old, next)
	}
	return t.inheritIntent(cmd, old, next)
}

// replaceExitCut 将原有效安排标记为已被替代并封存截止时刻。
func (t *approvalTicket) replaceExitCut(old *ent.HcmPerExitCurrent) error {
	return t.Tx.HcmPerExitCurrent.UpdateOne(old).Where(c.Version(old.Version), c.State("PENDING"), c.ClosedAtIsNil()).
		SetState("REPLACED").SetClosedAt(t.Now).SetUpdatedAt(t.Now).AddVersion(1).Exec(t.ctx)
}

// inheritedCutKey 实际收权沿用原键；首代未执行另立新键，改期后的同代替代沿用原键。
func inheritedCutKey(revision int64, old *ent.HcmPerExitCurrent) string {
	if old.CutAt == nil && old.CutoffEpoch <= 1 {
		return fmt.Sprintf("EXIT-%d-%d-%d", old.EmploymentID, revision, old.CutoffEpoch)
	}
	return *old.CutKey
}

// createInheritedCut 为新提交人开立同代同截止的新有效修订。
func (t *approvalTicket) createInheritedCut(old *ent.HcmPerExitCurrent, key string) (*ent.HcmPerExitCurrent, error) {
	return t.Tx.HcmPerExitCurrent.Create().SetTenantID(old.TenantID).SetBookID(old.BookID).SetEmploymentID(old.EmploymentID).
		SetPriorID(old.ID).SetRevisionID(t.row.ID).SetApprovalID(t.row.ID).SetSubmitBindingID(t.Value.Submitter.BindingID).
		SetLastDay(old.LastDay).SetState("PENDING").SetCutoffEpoch(old.CutoffEpoch).SetCutKey(key).SetNillableCutAt(old.CutAt).Save(t.ctx)
}

// inheritIntent 未执行的原指令只取消，来源不可改写。新修订沿用原截止和代次。
func (t *approvalTicket) inheritIntent(cmd *ent.HcmCommand, old, next *ent.HcmPerExitCurrent) error {
	due := t.execution.DueAt
	n, err := t.Tx.HcmPerDelivery.Update().Where(l.TenantID(old.TenantID), l.BookID(old.BookID), l.Kind("EXIT_CUT"), l.RevisionID(old.RevisionID),
		l.InstructionKey(*old.CutKey), l.TargetRef(fmt.Sprint(old.EmploymentID)), l.State("PENDING"), l.Attempt(0), l.NextAt(due),
		l.ReceiptKeyIsNil(), l.ReceiptRefIsNil(), l.LeaseUntilIsNil(), l.PayloadDigest(exitIntentDigest(old, due))).
		SetState("CANCELLED").SetUpdatedAt(t.Now).AddVersion(1).Save(t.ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return t.enqueueExitCut(cmd, next, due)
}

// reuseIntent 改期后的同代替代承接现有未发指令，不追加新的取消记录。
func (t *approvalTicket) reuseIntent(cmd *ent.HcmCommand, old, next *ent.HcmPerExitCurrent) error {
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

// exitIntentDigest 同一代次不同修订的指令必须分别核验。
func exitIntentDigest(cut *ent.HcmPerExitCurrent, due time.Time) string {
	return orgDigest(cut.ID, cut.EmploymentID, cut.RevisionID, cut.CutoffEpoch, cut.LastDay.Format(time.DateOnly), due.UTC(), cut.CutKey)
}
