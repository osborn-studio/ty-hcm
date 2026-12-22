// 汇总所有账套仍开放的分配，只改本次涉及的企业成员角色投影。
package memberwrite

import (
	"context"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// projectionSet 将新增、停用、续配分组，每组一次写入。
type projectionSet struct {
	create  []*ent.MembershipRoleCreate // 新关联
	disable []uint32                    // 已无开放分配的原关联
	renew   []uint32                    // 需重算有效期的原关联
	windows map[uint32]window           // 以平台关联主键定位起止和状态
}

// syncBatch 不按角色逐条查询，平台关联以企业为边界。
func syncBatch(ctx context.Context, tx *ent.Tx, inputs []Input, ids []int64) error {
	in := inputs[0]
	rows, err := tx.HcmAssignment.Query().Where(hcmassignment.TenantID(in.TenantID), hcmassignment.MembershipID(in.MembershipID),
		hcmassignment.RoleIDIn(ids...), hcmassignment.ValidUntilGT(in.At), openAssignment(in.At)).All(ctx)
	if err != nil {
		return err
	}
	// 保留其他账套的分配，不覆盖原有主角色标记。
	existing, err := batchProjections(ctx, tx, in, ids)
	if err != nil {
		return err
	}
	groups := byRole(rows)
	pending := projectionSet{windows: make(map[uint32]window)}
	// 本次调整的角色以外不变。
	for _, item := range inputs {
		pending.stage(tx, item, existing[item.RoleID], groups[item.RoleID])
	}
	return pending.apply(ctx, tx, in)
}

// batchProjections 查询全部待办角色的平台唯一关联。
func batchProjections(ctx context.Context, tx *ent.Tx, in Input, ids []int64) (map[int64]uint32, error) {
	roles := make([]uint32, len(ids))
	// 输入已核实可转换为平台标识。
	for i, id := range ids {
		roles[i] = uint32(id)
	}
	rows, err := tx.MembershipRole.Query().Where(membershiprole.TenantID(uint32(in.TenantID)),
		membershiprole.MembershipID(uint32(in.MembershipID)), membershiprole.RoleIDIn(roles...)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 返回角色到关联主键的对应关系。
	existing := make(map[int64]uint32, len(rows))
	for _, row := range rows {
		existing[int64(*row.RoleID)] = row.ID
	}
	return existing, nil
}

// byRole 预约撤销只缩短开放期间，已被完全覆盖的预约段不再参加投影。
func byRole(rows []*ent.HcmAssignment) map[int64][]*ent.HcmAssignment {
	grouped := make(map[int64][]*ent.HcmAssignment)
	// 这里只修改内存中的查询结果。
	for _, row := range rows {
		if row.RevokedAt != nil {
			row.ValidUntil = earliest(row.ValidUntil, *row.RevokedAt)
		}
		if row.ValidUntil.After(row.ValidFrom) {
			grouped[row.RoleID] = append(grouped[row.RoleID], row)
		}
	}
	return grouped
}

// stage 未分配不补建停用行，尚有分配则新增或续配。
func (p *projectionSet) stage(tx *ent.Tx, in Input, id uint32, rows []*ent.HcmAssignment) {
	if len(rows) == 0 {
		if id != 0 {
			p.disable = append(p.disable, id)
		}
		return
	}
	w := summarize(rows, in.At)
	// 新角色第一次产生平台关联。
	if id == 0 {
		p.create = append(p.create, projectionBuilder(tx, in, w))
		return
	}
	p.renew = append(p.renew, id)
	p.windows[id] = w
}

// apply 所有投影更新落在同一外层事务。
func (p projectionSet) apply(ctx context.Context, tx *ent.Tx, in Input) error {
	if len(p.create) > 0 {
		if err := tx.MembershipRole.CreateBulk(p.create...).Exec(ctx); err != nil {
			return err
		}
	}
	// 停用不改原分配人和起始时刻。
	if len(p.disable) > 0 {
		err := tx.MembershipRole.Update().Where(membershiprole.IDIn(p.disable...)).
			SetStatus(membershiprole.StatusDisabled).SetEndAt(in.At).Exec(ctx)
		if err != nil {
			return err
		}
	}
	if len(p.renew) == 0 {
		return nil
	}
	// 每个角色独立计算时间窗，保留既有关联编号。
	return tx.MembershipRole.Update().Where(membershiprole.IDIn(p.renew...)).
		SetAssignedAt(in.At).SetAssignedBy(uint32(in.ActorID)).Modify(p.patch).Exec(ctx)
}

// patch 用参数绑定一次更新所有续配行，包含未改动列作为数据库类型依据。
func (p projectionSet) patch(u *sql.UpdateBuilder) {
	u.Set(membershiprole.FieldStartAt, p.column(membershiprole.FieldStartAt, func(w window) any { return w.from }))
	u.Set(membershiprole.FieldEndAt, p.column(membershiprole.FieldEndAt, func(w window) any { return w.until }))
	u.Set(membershiprole.FieldStatus, p.column(membershiprole.FieldStatus, func(w window) any { return w.status }))
}

// column 列名仅来自 Ent，标识、时间和状态均由参数传入。
func (p projectionSet) column(field string, value func(window) any) sql.Querier {
	return sql.ExprFunc(func(b *sql.Builder) {
		b.WriteString("CASE ").Ident(membershiprole.FieldID)
		// 按主键映射每行的独立值。
		for _, id := range p.renew {
			b.WriteString(" WHEN ").Arg(id).WriteString(" THEN ").Arg(value(p.windows[id]))
		}
		b.WriteString(" ELSE ").Ident(field).WriteString(" END")
	})
}
