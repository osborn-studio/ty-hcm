// 角色引用回查、归档限制和撤权。
package roles

import (
	"context"
	"encoding/json"
	"strconv"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// references 使用有效和预约分配、在途任务、固定规则判断归档条件。
func (op *operation) references(ctx context.Context, tx *ent.Tx) error {
	tid, id := int64(op.actor.TenantID), int64(op.input.ID)
	now := op.now
	members, err := tx.HcmAssignment.Query().Where(hcmassignment.TenantID(tid), hcmassignment.RoleID(id),
		hcmassignment.ValidUntilGT(now), hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(now))).
		Unique(true).Select(hcmassignment.FieldMembershipID).Ints(ctx)
	// 不可将分配查询失败当作影响人数为零。
	if err != nil {
		return err
	}
	// 通用成员关联与业务分配复用同一成员标识，按人去重。
	op.impact.Members, err = op.countMembers(ctx, tx, members)
	if err != nil {
		return err
	}
	return op.dependencies(ctx, tx, tid, id)
}

// countMembers 计入 Holo 单独维护的当前和预约成员，排除已撤销或已结束的关系。
func (op *operation) countMembers(ctx context.Context, tx *ent.Tx, members []int) (int, error) {
	links, err := tx.MembershipRole.Query().Where(membershiprole.TenantID(op.actor.TenantID), membershiprole.RoleID(op.input.ID),
		membershiprole.DeletedAtIsNil(), membershiprole.StatusIn(membershiprole.StatusActive, membershiprole.StatusPending),
		membershiprole.Or(membershiprole.EndAtIsNil(), membershiprole.EndAtGT(op.now))).
		Unique(true).Select(membershiprole.FieldMembershipID).Ints(ctx)
	if err != nil {
		return 0, err
	}
	// 合并多账套的同一成员，不重复统计两个入口的同一分配。
	seen := make(map[int]bool, len(members)+len(links))
	for _, id := range append(members, links...) {
		seen[id] = true
	}
	return len(seen), nil
}

// dependencies 未结任务、规则引用与分配均阻止归档。
func (op *operation) dependencies(ctx context.Context, tx *ent.Tx, tid, id int64) error {
	var err error
	op.impact.Tasks, err = tx.HcmTask.Query().Where(hcmtask.TenantID(tid), hcmtask.RoleID(id), hcmtask.StateIn("OPEN", "BLOCKED")).Count(ctx)
	// 任务计数失败时停止预览。
	if err != nil {
		return err
	}
	op.impact.Rules, err = op.countRules(ctx, tx, tid, id)
	// 引用不明时不放行归档。
	if err != nil {
		return err
	}
	// 归档必须在所有未结引用处理完成之后。
	if op.input.Action == "DELETE" {
		return op.cleanDraft(ctx, tx)
	}
	if op.input.Action == "ARCHIVE" && (op.impact.Members+op.impact.Tasks+op.impact.Rules) > 0 {
		return ErrConflict
	}
	return nil
}

// countRules 包括当前生效、预约发布和已冻结在途修订的规则。
func (op *operation) countRules(ctx context.Context, tx *ent.Tx, tid, id int64) (int, error) {
	now := op.now
	rows, err := tx.HcmFlowRule.Query().Where(hcmflowrule.TenantID(tid), hcmflowrule.Or(
		hcmflowrule.And(hcmflowrule.ValidUntilGT(now), hcmflowrule.Or(hcmflowrule.RevokedAtIsNil(), hcmflowrule.RevokedAtGT(now))),
		func(s *sql.Selector) {
			r := sql.Table(hcmrevision.Table)
			s.Where(sql.In(s.C(hcmflowrule.FieldID), sql.Select(hcmrevision.FieldFlowRuleID).From(r).
				Where(sql.And(sql.EQ(r.C(hcmrevision.FieldTenantID), tid), sql.In(r.C(hcmrevision.FieldApprovalState), "PENDING", "BLOCKED")))))
		})).Select(hcmflowrule.FieldNodes).All(ctx)
	// 无法核实生效规则时保留角色。
	if err != nil {
		return 0, err
	}
	return matches(rows, id)
}

// matches 不重复计算同一规则中多次引用的角色。
func matches(rows []*ent.HcmFlowRule, id int64) (int, error) {
	count := 0
	// 每个固定审批版本仅计一次。
	for _, r := range rows {
		hit, err := usesRole(r.Nodes, id)
		// 损坏的节点数据不能当作没有引用。
		if err != nil {
			return 0, err
		}
		// 统计命中该角色的规则。
		if hit {
			count++
		}
	}
	return count, nil
}

// usesRole 支持 ProtoJSON 的数字或字符串标识，无法核准引用时中止。
func usesRole(nodes json.RawMessage, id int64) (bool, error) {
	var values []struct {
		RoleID json.RawMessage `json:"roleId"` // 固定节点角色
	}
	// 无法解析规则时停止变更。
	if err := json.Unmarshal(nodes, &values); err != nil {
		return false, err
	}
	// 逐节点核对固定规则引用。
	for _, node := range values {
		n, err := nodeRole(node.RoleID)
		// 节点标识无效时不得漏记引用。
		if err != nil {
			return false, err
		}
		// 一个角色在同一版本内可能多次出现。
		if n == id {
			return true, nil
		}
	}
	return false, nil
}

// nodeRole 兼容平台数字及 ProtoJSON 字符串主键。
func nodeRole(raw []byte) (int64, error) {
	// 指定人员和直属上级节点可缺省角色标识。
	if len(raw) == 0 || string(raw) == "null" {
		return 0, nil
	}
	// 去除 ProtoJSON 字符串外层引号。
	if raw[0] == '"' {
		raw = raw[1 : len(raw)-1]
	}
	return strconv.ParseInt(string(raw), 10, 64)
}

// update 按预期版本推进扩展记录并同步平台角色。
func (op *operation) update(ctx context.Context, tx *ent.Tx) error {
	r := op.impact.Row
	tid := op.actor.TenantID
	change := tx.HcmRoleProfile.UpdateOneID(int64(r.ID)).Where(hcmroleprofile.TenantID(int64(tid)),
		hcmroleprofile.Version(op.before.Version), hcmroleprofile.State(op.before.State), hcmroleprofile.Kind("CUSTOM")).
		SetNameKey(nameKey(r.Name)).SetState(r.State).AddVersion(1)
	// 仅归档时写入终止时刻。
	if r.State == "ARCHIVED" {
		change.SetArchivedAt(op.now)
	}
	// 扩展版本更新失败则不更改平台投影。
	if err := change.Exec(ctx); err != nil {
		return err
	}
	status := role.StatusOff
	// 与业务启用状态同步。
	if r.State == "ENABLED" {
		status = role.StatusOn
	}
	return tx.Role.UpdateOneID(r.ID).Where(role.TenantID(tid), role.IsProtectedEQ(false)).
		SetName(r.Name).SetDescription(r.Description).SetStatus(status).SetUpdatedBy(op.actor.UserID).Exec(ctx)
}

// revoke 同事务终止当前及预约分配、撤销成员范围并标记在途任务。
func (op *operation) revoke(ctx context.Context, tx *ent.Tx) error {
	tid, id := int64(op.actor.TenantID), int64(op.input.ID)
	now := op.now
	if err := op.endAssignments(ctx, tx, tid, id); err != nil {
		return err
	}
	err := tx.HcmMemberScope.Update().Where(hcmmemberscope.TenantID(tid), hcmmemberscope.RoleID(id),
		hcmmemberscope.ValidUntilGT(now), hcmmemberscope.Or(hcmmemberscope.RevokedAtIsNil(), hcmmemberscope.RevokedAtGT(now))).
		SetRevokedAt(now).AddVersion(1).Exec(ctx)
	// 范围撤销不完整时不得继续。
	if err != nil {
		return err
	}
	return op.disableMemberRole(ctx, tx, tid, id)
}

// endAssignments 按原角色批量终止同一批次的分配和授权来源。
func (op *operation) endAssignments(ctx context.Context, tx *ent.Tx, tid, id int64) error {
	now := op.now
	ids, err := tx.HcmAssignment.Query().Where(hcmassignment.TenantID(tid), hcmassignment.RoleID(id),
		hcmassignment.ValidUntilGT(now), hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(now))).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	if err = tx.HcmAssignment.Update().Where(hcmassignment.IDIn(ids...)).SetRevokedAt(now).AddVersion(1).Exec(ctx); err != nil {
		return err
	}
	return (grantbasis.Ending{Tenant: tid, Kind: grantbasis.Assignment, Rows: ids, At: now}).Close(ctx, tx)
}

// disableMemberRole 撤下平台投影，后续重新启用时不恢复成员。
func (op *operation) disableMemberRole(ctx context.Context, tx *ent.Tx, tid, id int64) error {
	err := tx.MembershipRole.Update().Where(membershiprole.TenantID(uint32(tid)), membershiprole.RoleID(uint32(id)),
		membershiprole.StatusIn(membershiprole.StatusPending, membershiprole.StatusActive)).SetStatus(membershiprole.StatusDisabled).Exec(ctx)
	// 平台关联未撤销时不得完成停用。
	if err != nil {
		return err
	}
	return op.blockTasks(ctx, tx, tid, id)
}

// blockTasks 以绑定角色为准，冻结的审批依据与已办记录保持原样。
func (op *operation) blockTasks(ctx context.Context, tx *ent.Tx, tid, id int64) error {
	q := tx.HcmTask.Query().Where(hcmtask.TenantID(tid), hcmtask.RoleID(id), hcmtask.State("OPEN"))
	tasks, err := q.Select(hcmtask.FieldRevisionID).All(ctx)
	// 没有在途任务时无需改动修订。
	if err != nil || len(tasks) == 0 {
		return err
	}
	ids := make([]int64, len(tasks))
	// 提取待办指向的修订，批量更新受阻状态。
	for i, item := range tasks {
		ids[i] = item.RevisionID
	}
	err = tx.HcmRevision.Update().Where(hcmrevision.TenantID(tid), hcmrevision.IDIn(ids...), hcmrevision.ApprovalState("PENDING")).
		SetApprovalState("BLOCKED").SetIssueCode("ROLE_DISABLED").SetIssueAt(op.now).AddVersion(1).Exec(ctx)
	// 审批修订和任务状态必须一致提交。
	if err != nil {
		return err
	}
	return tx.HcmTask.Update().Where(hcmtask.TenantID(tid), hcmtask.RoleID(id), hcmtask.State("OPEN")).
		SetState("BLOCKED").SetIssueCode("ROLE_DISABLED").AddVersion(1).Exec(ctx)
}
