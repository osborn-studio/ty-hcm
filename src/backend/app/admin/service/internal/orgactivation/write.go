// 组织字段和路径统一按稳定编号绑定参数，审计失败与业务投影共同回滚。
package orgactivation

import (
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
)

// write 整批迁移只推进一次企业版本，预约的历史有效区间不被改动。
func (b *batch) write(items []change) error {
	if err := b.project(items); err != nil {
		return err
	}
	n, err := b.tx.HcmOrgVersion.Update().Where(hcmorgversion.TenantID(int64(b.TenantID)),
		hcmorgversion.IDIn(b.pending...), hcmorgversion.AppliedAtIsNil(), hcmorgversion.EffectiveAtLTE(b.At)).
		SetAppliedAt(b.At).Save(b.ctx)
	if err != nil {
		return err
	}
	if n != len(b.pending) {
		return ErrConflict
	}
	// 若版本推进或任一审计写入失败，外层事务不得提交。
	guard, err := b.tx.HcmTenantGuard.UpdateOneID(int64(b.TenantID)).AddVersion(1).Save(b.ctx)
	if err != nil {
		return err
	}
	return b.record(items, guard.Version)
}

// project 指定审批允许写入的原目录字段，其他 Holo 展示信息和企业属性原样保留。
func (b *batch) project(items []change) error {
	ids := make([]uint32, len(items))
	for i, v := range items {
		ids[i] = v.node.ID
	}
	n, err := b.tx.OrgUnit.Update().Where(orgunit.TenantID(b.TenantID), orgunit.IDIn(ids...), orgunit.DeletedAtIsNil()).
		SetUpdatedAt(b.At).Modify(func(u *sql.UpdateBuilder) { patch(u, items) }).Save(b.ctx)
	if err != nil {
		return err
	}
	if n != len(items) {
		return ErrConflict
	}
	return nil
}

// patch 同步所有受影响的路径和审计用户，仅对直接生效节点替换业务字段。
func patch(u *sql.UpdateBuilder, items []change) {
	var direct []change
	for _, item := range items {
		if int64(item.node.ID) == item.source.OrgID {
			direct = append(direct, item)
		}
	}
	column(u, items, orgunit.FieldPath, func(c change) any { return c.path })
	column(u, items, orgunit.FieldUpdatedBy, func(c change) any { return c.source.ActorID })
	// 组织版本中的空上级、空负责人明确写入数据库空值。
	column(u, direct, orgunit.FieldParentID, func(c change) any { return optional(c.node.ParentID) })
	column(u, direct, orgunit.FieldLeaderID, func(c change) any { return optional(c.node.LeaderID) })
	column(u, direct, orgunit.FieldType, func(c change) any { return Type(c.node.Kind) })
	column(u, direct, orgunit.FieldStatus, func(c change) any { return c.node.Status })
	column(u, direct, orgunit.FieldCode, func(c change) any { return c.node.Code })
	column(u, direct, orgunit.FieldName, func(c change) any { return c.node.Name })
}

// optional 将未指定的组织或负责人标识写为 NULL。
func optional(id uint32) any {
	if id == 0 {
		return nil
	}
	return id
}

// column 列名来自 Ent 生成常量，动态值全部通过参数绑定。
func column(u *sql.UpdateBuilder, items []change, field string, value func(change) any) {
	if len(items) == 0 {
		return
	}
	u.Set(field, sql.ExprFunc(func(b *sql.Builder) {
		b.WriteString("CASE ").Ident(orgunit.FieldID)
		for _, item := range items {
			b.WriteString(" WHEN ").Arg(item.node.ID).WriteString(" THEN ").Arg(value(item))
		}
		b.WriteString(" ELSE ").Ident(field).WriteString(" END")
	}))
}
