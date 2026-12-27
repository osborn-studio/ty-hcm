// 旧命令说明补登记仅限本次退钥任务锁内，任何后续验读或换版失败均一并回滚。
package data

import (
	"context"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// lockRotation 优先取本件用途锁。只有旧命令说明确实没有用途时可用本版退钥指令。
func (r SecretRepo) lockRotation(ctx context.Context, tx *ent.Tx, ref SecretRef, old int32) error {
	use, err := firstUseJob(ctx, tx, ref.Tenant, ref.ID)
	if err == nil {
		return lockKnownUse(ctx, tx, use)
	}
	if !ent.IsNotFound(err) || (ref.Item != "FIELD_REASON" && ref.Item != "DECISION_REASON") {
		return err
	}
	// 退钥指令须在锁前后复核同一企业、用途、版本。没有调度来源时拒绝回填。
	edition := KeyEdition{ref.Tenant, ref.Item, old}
	if err = lockScheduled(ctx, tx, ref.Tenant, jobSource[KeyEdition]{edition, r.Jobs.Retire}); err != nil {
		return err
	}
	return ref.restoreReasonUse(ctx, tx, old)
}

// restoreReasonUse 锁内再核原件、原命令以及本次没有其他保留项，绝不重启已关闭用途。
func (ref SecretRef) restoreReasonUse(ctx context.Context, tx *ent.Tx, old int32) error {
	found, err := tx.HcmPerRetention.Query().Where(u.TenantID(ref.Tenant), u.SecretID(ref.ID)).Exist(ctx)
	if err != nil || found {
		return errSecret
	}
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(ref.Tenant), s.ID(ref.ID), s.UID(ref.UID), s.Item(ref.Item),
		s.Version(ref.Version), s.KeyVersion(old), s.EraseState("OPEN"), s.CaseIDIsNil(), s.PersonIDIsNil(), s.BatchIDIsNil()).Only(ctx)
	if err != nil || row.CommandID == nil {
		return errSecret
	}
	// 使用原始受理时刻，重封不重新起算期限。
	cmd, err := ref.reasonCommand(ctx, tx, *row.CommandID)
	if err != nil {
		return err
	}
	return tx.HcmPerRetention.Create().SetTenantID(ref.Tenant).SetBookID(*cmd.BookID).SetSecretID(ref.ID).
		SetScopeKey(fmt.Sprintf("%s/%d", ref.Item, cmd.ID)).SetFromAt(cmd.CreatedAt).SetState("OPEN").Exec(ctx)
}

// reasonCommand 只认指定、权限设置、接手和实际处置所产生的已受理命令及其原事件。
func (ref SecretRef) reasonCommand(ctx context.Context, tx *ent.Tx, id int64) (*ent.HcmCommand, error) {
	actions := []string{"PER_STEWARDS_SET", "PER_FIELDS_SAVE"}
	if ref.Item == "DECISION_REASON" {
		actions = []string{"PER_TAKEOVER", "PER_BLOCK", "PER_RESTORE", "PER_CANCEL", "PER_CONFIRM_CANCEL", "PER_NO_SHOW", "PER_TERMINATE"}
	}
	cmd, err := tx.HcmCommand.Query().Where(c.ID(id), c.TenantID(ref.Tenant), c.BookIDNotNil(), c.ActionCodeIn(actions...), c.Outcome("COMPLETED")).Only(ctx)
	if err != nil || cmd.CreatedAt.IsZero() {
		return nil, errSecret
	}
	// 历史事件沿用原命令的账套、动作和受理号。
	ok, err := tx.HcmEvent.Query().Where(e.CommandID(cmd.ID), e.TenantID(cmd.TenantID), e.BookID(*cmd.BookID), e.EventCode(cmd.ActionCode)).Exist(ctx)
	if err != nil || !ok {
		return nil, errSecret
	}
	return cmd, nil
}
