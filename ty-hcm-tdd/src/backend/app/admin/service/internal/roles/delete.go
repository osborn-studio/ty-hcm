// 仅首版且没有历史引用的自定义草稿允许删除，业务受理和审计独立保留。
package roles

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/directorychange"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiporgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
)

// cleanDraft 在预览和确认时均核验全历史，已结束的关系也不能丢弃。
func (op *operation) cleanDraft(ctx context.Context, tx *ent.Tx) error {
	if op.before.Version != 1 || op.before.State != "DRAFT" || op.impact.Members+op.impact.Rules+op.impact.Tasks > 0 {
		return ErrConflict
	}
	// 内部历史及通用引用存在时只能保留身份，必要时归档。
	if err := op.unused(ctx, tx); err != nil {
		return err
	}
	// 包含失效及撤销的历史流程，不依赖当前在途状态。
	rows, err := tx.HcmFlowRule.Query().Where(hcmflowrule.TenantID(int64(op.actor.TenantID))).Select(hcmflowrule.FieldNodes).All(ctx)
	if err != nil {
		return err
	}
	count, err := matches(rows, int64(op.input.ID))
	if count > 0 {
		return ErrConflict
	}
	return err
}

// unused 企业内任何目录变更、角色业务事件或使用记录都阻止删除。
func (op *operation) unused(ctx context.Context, tx *ent.Tx) error {
	tenant, id := op.actor.TenantID, op.input.ID
	// 保留创建事件，其余角色事件视作使用历史。
	changed, err := tx.HcmEvent.Query().Where(hcmevent.TenantID(int64(tenant)), hcmevent.ObjectKey(op.objectKey()), hcmevent.EventCodeNEQ("ROLE_CREATE")).Exist(ctx)
	if err != nil {
		return err
	}
	edited, err := tx.DirectoryChange.Query().Where(directorychange.TenantID(tenant), directorychange.Resource("role"), directorychange.ObjectID(id)).Exist(ctx)
	if err != nil {
		return err
	}
	if changed || edited {
		return ErrConflict
	}
	return op.unreferenced(ctx, tx)
}

// unreferenced 一次查询核对全部使用同一 tenant_id、role_id 的关系表，含已失效和已撤销记录。
func (op *operation) unreferenced(ctx context.Context, tx *ent.Tx) error {
	tid, id := int64(op.actor.TenantID), int64(op.input.ID)
	tables := []string{membership.Table, membershiporgunit.Table, membershiprole.Table, rolepermission.Table,
		hcmassignment.Table, hcmgrant.Table, hcmmemberscope.Table, hcmtask.Table}
	// 只拼装 Ent 生成的表和列引用，所有子查询在同一条语句中执行。
	used, err := tx.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(tid), hcmroleprofile.ID(id), func(s *sql.Selector) {
		refs := make([]*sql.Predicate, 0, len(tables))
		for _, name := range tables {
			table := sql.Table(name)
			refs = append(refs, sql.Exists(sql.Select(table.C(hcmassignment.FieldRoleID)).From(table).Where(sql.And(
				sql.EQ(table.C(hcmassignment.FieldTenantID), tid), sql.EQ(table.C(hcmassignment.FieldRoleID), id)))))
		}
		s.Where(sql.Or(refs...))
	}).Exist(ctx)
	if used {
		return ErrConflict
	}
	return err
}

// deleteDraft 沿用平台逻辑删除并保留稳定编码，释放可重用的业务名称，任何失败随审计一起回滚。
func (op *operation) deleteDraft(ctx context.Context, tx *ent.Tx) error {
	tid, id := op.actor.TenantID, op.input.ID
	err := tx.Role.UpdateOneID(id).Where(role.TenantID(tid), role.IsProtectedEQ(false), role.TypeEQ(role.TypeTenant),
		role.StatusEQ(role.StatusOff), role.DeletedAtIsNil()).SetDeletedAt(op.now).SetDeletedBy(op.actor.UserID).Exec(ctx)
	if err != nil {
		return err
	}
	// 平台行和扩展行均须仍为该企业未变更的草稿。
	return tx.HcmRoleProfile.DeleteOneID(int64(id)).Where(hcmroleprofile.TenantID(int64(tid)), hcmroleprofile.Kind("CUSTOM"),
		hcmroleprofile.State("DRAFT"), hcmroleprofile.Version(1), hcmroleprofile.ArchivedAtIsNil()).Exec(ctx)
}
