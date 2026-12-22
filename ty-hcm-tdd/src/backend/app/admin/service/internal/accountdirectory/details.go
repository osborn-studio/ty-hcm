// 当前页账号的成员及身份版本使用固定次数的批量查询装配。
package accountdirectory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// facts 保存当前页账号的批量详情。
type facts struct {
	members     map[uint32]*ent.Membership       // 当前有效成员，按账号索引
	memberSet   map[uint32]struct{}              // 当前有效成员主键集合
	epochs      map[uint32]*ent.HcmAccountEpoch  // 账号失效版本
	roles       map[uint32][]string              // 成员当前有效角色名称
	bindings    map[uint32]*ent.HcmPersonBinding // 账号当前人员绑定
	assignments map[uint32]int64                 // 成员当前及预约分配数
	delegations map[uint32]int64                 // 成员当前及预约委托数
}

// buildRows 批量读取并映射当前页账号，不读取任何凭据字段。
func buildRows(ctx context.Context, db *ent.Client, scope Scope, users []*ent.User) ([]Row, error) {
	// 空页不执行任何详情查询。
	if len(users) == 0 {
		return []Row{}, nil
	}
	loaded, err := loadFacts(ctx, db, scope, userIDs(users))
	// 成员或版本读取失败时不返回部分详情。
	if err != nil {
		return nil, err
	}
	// 角色读取失败时不返回部分详情。
	if err = loadRoleNames(ctx, db, scope, &loaded); err != nil {
		return nil, err
	}
	// 影响数据读取失败时不返回部分详情。
	if err = loadImpacts(ctx, db, scope, &loaded); err != nil {
		return nil, err
	}
	rows := make([]Row, 0, len(users))
	// 按已排序的账号顺序装配，证据歧义时跳过。
	for _, u := range users {
		if row, ok := makeRow(u, loaded); ok {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// userIDs 提取批量查询所需的账号标识。
func userIDs(users []*ent.User) []uint32 {
	ids := make([]uint32, len(users))
	// 保持当前页顺序提取账号主键。
	for i, u := range users {
		ids[i] = u.ID
	}
	return ids
}

// loadFacts 分两次批量读取成员和账号版本。
func loadFacts(ctx context.Context, db *ent.Client, scope Scope, ids []uint32) (facts, error) {
	loaded := facts{members: map[uint32]*ent.Membership{}, memberSet: map[uint32]struct{}{}, epochs: map[uint32]*ent.HcmAccountEpoch{},
		roles: map[uint32][]string{}, bindings: map[uint32]*ent.HcmPersonBinding{}, assignments: map[uint32]int64{}, delegations: map[uint32]int64{}}
	members, err := db.Membership.Query().Where(membership.TenantID(scope.TenantID), membership.UserIDIn(ids...),
		membership.DeletedAtIsNil(), membership.StatusEQ(membership.StatusActive), currentMemberWindow(scope)).All(ctx)
	// 成员读取失败时停止后续装配。
	if err != nil {
		return loaded, err
	}
	loaded.collectMembers(members)
	epochs, err := db.HcmAccountEpoch.Query().Where(hcmaccountepoch.IDIn(memberEpochIDs(ids)...)).All(ctx)
	// 版本读取失败时不使用旧版本。
	if err != nil {
		return loaded, err
	}
	// 按账号主键归集失效版本。
	for _, e := range epochs {
		loaded.epochs[uint32(e.ID)] = e
	}
	return loaded, nil
}

// currentMemberWindow 与账号过滤使用完全相同的成员有效区间。
func currentMemberWindow(scope Scope) predicate.Membership {
	return membership.And(
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(scope.At)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(scope.At)),
	)
}

// memberEpochIDs 将账号标识转换为版本表主键类型。
func memberEpochIDs(ids []uint32) []int64 {
	out := make([]int64, len(ids))
	// 逐项转换平台主键类型。
	for i, id := range ids {
		out[i] = int64(id)
	}
	return out
}

// makeRow 仅装配证据仍完整的账号。
func makeRow(u *ent.User, loaded facts) (Row, bool) {
	m, mok := loaded.members[u.ID]
	e, eok := loaded.epochs[u.ID]
	// 成员歧义或证据缺失时不得返回账号。
	if !mok || !eok || m == nil {
		return Row{}, false
	}
	row := Row{ID: u.ID, MembershipID: m.ID, Username: text(u.Username), Realname: text(u.Realname),
		Status: status(u.Status), Epoch: e.Version, StartAt: m.StartAt, EndAt: m.EndAt, Roles: roleNames(loaded, m.ID),
		Assignments: loaded.assignments[m.ID], Delegations: loaded.delegations[m.ID]}
	applyBinding(&row, loaded.bindings[u.ID])
	return row, true
}

// applyBinding 仅装配快照时刻已开始且未结束的人员关联。
func applyBinding(row *Row, binding *ent.HcmPersonBinding) {
	// 未绑定账号保留零值关联字段。
	if binding == nil {
		return
	}
	row.BindingID, row.PersonKey, row.BoundAt = binding.ID, binding.PersonKey, &binding.BoundAt
}

// roleNames 无有效角色时返回稳定的空数组。
func roleNames(loaded facts, membershipID uint32) []string {
	// 有有效角色时返回已排序名称。
	if names := loaded.roles[membershipID]; names != nil {
		return names
	}
	return []string{}
}

// text 安全读取平台可空文本。
func text(value *string) string {
	// 空文本按空字符串输出。
	if value == nil {
		return ""
	}
	return *value
}

// status 安全读取平台可空状态。
func status(value *user.Status) string {
	// 空状态按空字符串输出。
	if value == nil {
		return ""
	}
	return string(*value)
}

// collectMembers 账号键用于查成员，成员键用于核对委托双方。
func (loaded *facts) collectMembers(members []*ent.Membership) {
	// 同一账号出现多条活跃成员时标记歧义，禁止任意选用一条。
	for _, m := range members {
		// 无账号引用的异常记录不参与装配。
		if m.UserID == nil {
			continue
		}
		// 已存在成员时保留歧义标记。
		if _, exists := loaded.members[*m.UserID]; exists {
			loaded.members[*m.UserID] = nil
			continue
		}
		loaded.members[*m.UserID] = m
		loaded.memberSet[m.ID] = struct{}{}
	}
}
