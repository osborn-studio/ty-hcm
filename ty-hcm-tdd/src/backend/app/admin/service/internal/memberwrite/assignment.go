// 成员角色分配和独立数据范围的 Ent 写入。
package memberwrite

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// newAssignment 建立固定本次人员绑定的新分配历史行。
func newAssignment(ctx context.Context, tx *ent.Tx, in Input) (*ent.HcmAssignment, error) {
	return assignmentBuilder(tx, in).Save(ctx)
}

// assignmentBuilder 单项办理和批量办理共用同一套分配字段。
func assignmentBuilder(tx *ent.Tx, in Input) *ent.HcmAssignmentCreate {
	return tx.HcmAssignment.Create().SetTenantID(in.TenantID).SetBookID(in.BookID).
		SetMembershipID(in.MembershipID).SetRoleID(in.RoleID).SetBindingID(in.BindingID).
		SetAssignedBy(in.ActorID).SetReason(in.Reason).SetValidFrom(in.From).SetValidUntil(in.Until)
}

// newScopes 使用一次批量语句写入全部分配范围。
func newScopes(ctx context.Context, tx *ent.Tx, in Input, assignmentID int64) error {
	// 空范围允许建立分配，但不产生任何数据范围。
	if len(in.Scopes) == 0 {
		return nil
	}
	builders := make([]*ent.HcmMemberScopeCreate, 0, len(in.Scopes))
	// 循环仅构造写入器，不执行逐条查询或逐条写入。
	for _, scope := range in.Scopes {
		builders = append(builders, scopeBuilder(tx, in, assignmentID, scope))
	}
	return tx.HcmMemberScope.CreateBulk(builders...).Exec(ctx)
}

// scopeBuilder 将一条已核范围映射为 Ent 批量写入器。
func scopeBuilder(tx *ent.Tx, in Input, assignmentID int64, scope Scope) *ent.HcmMemberScopeCreate {
	return tx.HcmMemberScope.Create().SetTenantID(in.TenantID).SetBookID(in.BookID).
		SetAssignmentID(assignmentID).SetGrantID(scope.GrantID).SetRoleID(in.RoleID).
		SetScopeKind(scope.Kind).SetScopeKey(scope.Key).SetNillableGroupKey(optionalGroup(scope.Group)).
		SetSourceVersion(scope.Source).SetReason(in.Reason).SetDateFrom(scope.DateFrom).SetDateTo(scope.DateTo).
		SetValidFrom(in.From).SetValidUntil(in.Until)
}

// optionalGroup 将空工资组约束映射为数据库 NULL。
func optionalGroup(group string) *string {
	// 空字符串不落成有效约束值。
	if group == "" {
		return nil
	}
	return &group
}
