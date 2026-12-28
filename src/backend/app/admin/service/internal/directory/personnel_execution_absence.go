// 入职取消只关闭本次入职单和对应本人入口，执行保留终止证据。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	access "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// closeCancelledEntry 与原决定同一事务，未发本人入口的单无需生成到期任务。
func (t *approvalTicket) closeCancelledEntry(d *ent.HcmPerDocket, cmd *ent.HcmCommand) error {
	if err := t.moveDocket(d, "CANCELLED"); err != nil {
		return err
	}
	r, err := t.Tx.HcmPerEntryAccess.Query().Where(access.TenantID(d.TenantID), access.BookID(d.BookID), access.CaseID(d.CaseID), access.StateNEQ("INVALID")).Only(t.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 账号已按审批关联范围先锁定，到期任务沿用本人入口回收流程。
	return data.CancelEntry(t.ctx, t.Tx, data.EntryExpiry{Tenant: t.Actor.TenantID, User: uint32(r.UserID), Epoch: r.Epoch, Access: r.ID, Version: r.Version, Command: cmd.ID, At: t.Now})
}
