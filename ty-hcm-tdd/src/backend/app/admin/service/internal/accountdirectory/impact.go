// 人员绑定与影响数据按当前页账号和成员批量统计。
package accountdirectory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// loadImpacts 批量读取当前绑定及分配、委托影响数。
func loadImpacts(ctx context.Context, db *ent.Client, scope Scope, loaded *facts) error {
	// 当前绑定读取失败时中止。
	if err := loadBindings(ctx, db, scope, loaded); err != nil {
		return err
	}
	// 分配统计失败时中止。
	if err := loadAssignments(ctx, db, scope, loaded); err != nil {
		return err
	}
	return loadDelegations(ctx, db, scope, loaded)
}

// loadBindings 只读取快照前已开始且尚未结束的当前绑定。
func loadBindings(ctx context.Context, db *ent.Client, scope Scope, loaded *facts) error {
	ids := make([]uint32, 0, len(loaded.members))
	// 提取当前页账号主键。
	for id := range loaded.members {
		ids = append(ids, id)
	}
	bindings, err := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserIDIn(memberEpochIDs(ids)...),
		hcmpersonbinding.EndedAtIsNil(), hcmpersonbinding.BoundAtLTE(scope.At)).All(ctx)
	// 按账号主键归集当前绑定。
	for _, binding := range bindings {
		loaded.bindings[uint32(binding.UserID)] = binding
	}
	return err
}

// loadAssignments 一次查询统计当前页成员的有效及预约分配。
func loadAssignments(ctx context.Context, db *ent.Client, scope Scope, loaded *facts) error {
	query := db.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(scope.TenantID)),
		hcmassignment.MembershipIDIn(memberInt64IDs(loaded.members)...), hcmassignment.ValidUntilGT(scope.At),
		hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(scope.At)))
	// 共享详情已排除未覆盖关系，单账查询只统计本账套。
	if !scope.Shared {
		query.Where(hcmassignment.BookID(scope.BookID))
	}
	rows, err := query.Select(hcmassignment.FieldMembershipID).All(ctx)
	// 按成员主键累计当前及预约分配。
	for _, row := range rows {
		loaded.assignments[uint32(row.MembershipID)]++
	}
	return err
}

// loadDelegations 一次查询统计委托或受托任一身份命中的记录。
func loadDelegations(ctx context.Context, db *ent.Client, scope Scope, loaded *facts) error {
	ids := memberInt64IDs(loaded.members)
	query := db.HcmDelegation.Query().Where(hcmdelegation.TenantID(int64(scope.TenantID)),
		hcmdelegation.Or(hcmdelegation.PrincipalMemberIDIn(ids...), hcmdelegation.DelegateMemberIDIn(ids...)),
		hcmdelegation.ValidUntilGT(scope.At), hcmdelegation.Or(hcmdelegation.RevokedAtIsNil(), hcmdelegation.RevokedAtGT(scope.At)))
	// 共享详情按企业统计双方影响，单账查询不扩大可见范围。
	if !scope.Shared {
		query.Where(hcmdelegation.BookID(scope.BookID))
	}
	rows, err := query.Select(hcmdelegation.FieldPrincipalMemberID, hcmdelegation.FieldDelegateMemberID).All(ctx)
	// 每条委托分别累计当前页双方成员。
	for _, row := range rows {
		countDelegation(loaded, row)
	}
	return err
}

// memberInt64IDs 提取影响表使用的成员标识类型。
func memberInt64IDs(members map[uint32]*ent.Membership) []int64 {
	ids := make([]int64, 0, len(members))
	// 歧义成员不参与影响统计。
	for _, m := range members {
		if m != nil {
			ids = append(ids, int64(m.ID))
		}
	}
	return ids
}

// countDelegation 同一记录对当前页委托双方分别计数。
func countDelegation(loaded *facts, row *ent.HcmDelegation) {
	principal, delegate := uint32(row.PrincipalMemberID), uint32(row.DelegateMemberID)
	// 委托方属于当前页时计数。
	if _, ok := loaded.memberSet[principal]; ok {
		loaded.delegations[principal]++
	}
	// 受托方属于当前页时计数。
	if _, ok := loaded.memberSet[delegate]; ok {
		loaded.delegations[delegate]++
	}
}
