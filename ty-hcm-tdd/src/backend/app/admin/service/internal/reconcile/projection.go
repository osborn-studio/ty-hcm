// 在同一只读快照内核对账套分配和平台投影。反向不从平台角色推导业务范围。
package reconcile

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// conflicts 在同一事务内核对账套与目录关系，任一查询失败都不得返回部分快照。
func conflicts(ctx context.Context, db *ent.Client) ([]Key, error) {
	result, err := projectionConflicts(ctx, db)
	if err != nil {
		return nil, err
	}
	links, err := affiliationConflicts(ctx, db)
	// 统一按表名和原主键报告两类冲突。
	if err != nil {
		return nil, err
	}
	result = append(result, links...)
	sortKeys(result)
	return result, nil
}

// projectionConflicts 一次查询全部尚有效或已经预约但缺少平台关系的账套分配。
func projectionConflicts(ctx context.Context, db *ent.Client) ([]Key, error) {
	now := time.Now().UTC()
	ids, err := db.HcmAssignment.Query().Where(hcmassignment.ValidUntilGT(now),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(now)), missingLink).
		Order(ent.Asc(hcmassignment.FieldID)).IDs(ctx)
	// 不能把依赖查询失败解释为无冲突。
	if err != nil {
		return nil, err
	}
	result := make([]Key, 0, len(ids))
	// 仅输出分配编号，不含人员信息。
	for _, id := range ids {
		result = append(result, Key{hcmassignment.Table, id})
	}
	return result, nil
}

// missingLink 要求汇总关系覆盖同企业、同成员、同角色实际剩余的授权区间。
func missingLink(s *sql.Selector) {
	m := sql.Table(membershiprole.Table).As("projected")
	q := sql.Select(m.C(membershiprole.FieldID)).From(m).Where(sql.And(
		sql.ColumnsEQ(m.C(membershiprole.FieldTenantID), s.C(hcmassignment.FieldTenantID)),
		sql.ColumnsEQ(m.C(membershiprole.FieldMembershipID), s.C(hcmassignment.FieldMembershipID)),
		sql.ColumnsEQ(m.C(membershiprole.FieldRoleID), s.C(hcmassignment.FieldRoleID)),
		sql.IsNull(m.C(membershiprole.FieldDeletedAt)),
		sql.In(m.C(membershiprole.FieldStatus), membershiprole.StatusActive, membershiprole.StatusPending)))
	// 无边界表示平台关系本身没有时限，实际业务仍按各账套授权时段计算。
	q.Where(sql.ExprP("(projected.start_at IS NULL OR projected.start_at <= GREATEST(CURRENT_TIMESTAMP, hcm_assignment.valid_from))"))
	q.Where(sql.ExprP("(projected.end_at IS NULL OR projected.end_at >= LEAST(hcm_assignment.valid_until, hcm_assignment.revoked_at))"))
	s.Where(sql.NotExists(q))
}
