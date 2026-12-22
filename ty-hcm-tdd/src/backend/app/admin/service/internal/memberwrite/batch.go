// 批量分配共用企业和账套锁，调用者负责版本、审计和整体提交回滚。
package memberwrite

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ApplyBatch 仅受理同一账号本次选账的业务角色，每个角色只出现一次。
func ApplyBatch(ctx context.Context, tx *ent.Tx, inputs []Input) (map[int64]int64, error) {
	ids, err := batchRoles(tx, inputs)
	if err != nil {
		return nil, err
	}
	// 先整体确认旧分配，避免只处理了前一部分角色。
	if err = closeBatch(ctx, tx, inputs, ids); err != nil {
		return nil, err
	}
	// 新分配、范围和跨账套投影均由外层统一提交。
	added, err := addBatch(ctx, tx, inputs)
	if err != nil {
		return nil, err
	}
	if err = syncBatch(ctx, tx, inputs, ids); err != nil {
		return nil, err
	}
	return added, nil
}

// batchRoles 拒绝串账、跨成员和重复角色。
func batchRoles(tx *ent.Tx, inputs []Input) ([]int64, error) {
	if len(inputs) == 0 || inputs[0].BindingID <= 0 {
		return nil, roles.ErrInvalid
	}
	first := inputs[0]
	ids := make([]int64, 0, len(inputs))
	seen := make(map[int64]bool)
	// 先在内存中核对批次主体与每一条数据范围。
	for _, in := range inputs {
		if seen[in.RoleID] || validateInput(tx, in) != nil || !sameBatch(first, in) {
			return nil, roles.ErrInvalid
		}
		ids = append(ids, in.RoleID)
		seen[in.RoleID] = true
	}
	return ids, nil
}

// sameBatch 身份、账套、操作者和办理时刻必须完全一致。
func sameBatch(a, b Input) bool {
	return a.TenantID == b.TenantID && a.BookID == b.BookID && a.BindingID == b.BindingID &&
		a.MembershipID == b.MembershipID && a.ActorID == b.ActorID && a.At.Equal(b.At)
}

// closeBatch 只加载本账套将要关闭的当前及预约分配。
func closeBatch(ctx context.Context, tx *ent.Tx, inputs []Input, ids []int64) error {
	in := inputs[0]
	rows, err := tx.HcmAssignment.Query().Where(hcmassignment.TenantID(in.TenantID), hcmassignment.BookID(in.BookID),
		hcmassignment.MembershipID(in.MembershipID), hcmassignment.RoleIDIn(ids...), hcmassignment.ValidUntilGT(in.At),
		openAssignment(in.At)).All(ctx)
	if err != nil {
		return err
	}
	// 批量核实目标后关闭旧分配及范围。
	old, err := batchPrior(inputs, rows)
	if err != nil {
		return err
	}
	return closeIDs(ctx, tx, in, old)
}

// batchPrior 撤销须有旧分配，其他身份遗留的分配不可借改配关闭。
func batchPrior(inputs []Input, rows []*ent.HcmAssignment) ([]int64, error) {
	ids := make([]int64, 0, len(rows))
	seen := make(map[int64]bool)
	// 当前授权和预约授权并存时不擅自合并。
	for _, row := range rows {
		if row.BindingID == nil || *row.BindingID != inputs[0].BindingID || seen[row.RoleID] {
			return nil, roles.ErrConflict
		}
		seen[row.RoleID] = true
		ids = append(ids, row.ID)
	}
	// 本次撤销必须指向已加载的明确分配。
	for _, in := range inputs {
		if in.Revoke && !seen[in.RoleID] {
			return nil, roles.ErrConflict
		}
	}
	return ids, nil
}

// addBatch 批量建立新分配，按实际角色编号关联范围。
func addBatch(ctx context.Context, tx *ent.Tx, inputs []Input) (map[int64]int64, error) {
	creates := make([]*ent.HcmAssignmentCreate, 0, len(inputs))
	ids := make(map[int64]int64, len(inputs))
	// 撤销在回执中保留零编号。
	for _, in := range inputs {
		ids[in.RoleID] = 0
		if !in.Revoke {
			creates = append(creates, assignmentBuilder(tx, in))
		}
	}
	if len(creates) == 0 {
		return ids, nil
	}
	rows, err := tx.HcmAssignment.CreateBulk(creates...).Save(ctx)
	if err != nil {
		return nil, err
	}
	// 按角色回填，避免依赖数据库返回顺序。
	for _, row := range rows {
		ids[row.RoleID] = row.ID
	}
	return ids, addScopes(ctx, tx, inputs, ids)
}

// addScopes 全部角色的个人范围使用同一批写入。
func addScopes(ctx context.Context, tx *ent.Tx, inputs []Input, ids map[int64]int64) error {
	var creates []*ent.HcmMemberScopeCreate
	// 每一项范围只关联所属角色的新分配。
	for _, in := range inputs {
		if !in.Revoke && ids[in.RoleID] <= 0 {
			return roles.ErrConflict
		}
		for _, scope := range in.Scopes {
			creates = append(creates, scopeBuilder(tx, in, ids[in.RoleID], scope))
		}
	}
	if len(creates) == 0 {
		return nil
	}
	return tx.HcmMemberScope.CreateBulk(creates...).Exec(ctx)
}
