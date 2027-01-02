// 成员关联按有效组织、岗位所属组织、可授角色及操作者权限校验。
package directory

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
)

// authorize 保护平台管理员及本人账号，不允许绕过目录权限给自己增加角色。
func (e *userEdit) authorize(ctx context.Context, db *ent.Client) error {
	toggle := e.Has("status") && e.current.Status != e.Data.Status
	if e.current.Protected && !e.Admin || toggle && (e.Workspace || e.current.Protected || e.current.Id == e.ActorID) {
		return ErrForbidden
	}
	// 掩码内独立更新组织、岗位时一并复核相互归属。
	if e.Has("orgUnitIds") || e.Has("positionIds") || e.bookUser() && e.Has("primaryPositionId") {
		if err := e.checkOrgPositions(ctx, db); err != nil {
			return err
		}
	}
	if e.changed("roleIds", e.current.RoleIds, e.Data.RoleIds) {
		if !e.canEditRoles() {
			return ErrForbidden
		}
		return e.checkRoles(ctx, db)
	}
	return nil
}

// canEditRoles 两个页面均以账号为变更目标，整合模式同时核验两个目录的读写权。
func (e *userEdit) canEditRoles() bool {
	if e.current.Protected || e.current.Id == e.ActorID {
		return false
	}
	if !e.Workspace {
		return e.canRead("role")
	}
	return Allowed(e.Codes, "user", true) && Allowed(e.Codes, "role", true)
}

// canRead 调整关联前要求能够看见相应目录。
func (e *userEdit) canRead(kind string) bool { return e.Admin || Allowed(e.Codes, kind, false) }

// changed 区分未提交的关联与主动清空。
func (e *userEdit) changed(key string, current, next []uint32) bool {
	return e.Has(key) && !slices.Equal(current, next)
}

// checkOrgPositions 未修改的组织或岗位也参与归属校验，避免孤立岗位。
func (e *userEdit) checkOrgPositions(ctx context.Context, db *ent.Client) error {
	orgs, positions := e.current.OrgUnitIds, e.current.PositionIds
	if e.changed("orgUnitIds", orgs, e.Data.OrgUnitIds) {
		if !e.canRead("org") {
			return ErrForbidden
		}
		orgs = e.Data.OrgUnitIds
	}
	// 岗位变更需要独立可见资格。
	if e.changed("positionIds", positions, e.Data.PositionIds) {
		if !e.canRead("position") {
			return ErrForbidden
		}
		positions = e.Data.PositionIds
	}
	if err := e.checkOrgs(ctx, db, orgs); err != nil {
		return err
	}
	if err := e.checkPositions(ctx, db, orgs, positions); err != nil {
		return err
	}
	if err := e.choosePrimary(ctx, db, positions); err != nil {
		return err
	}
	return e.checkScope(ctx, db, orgs, positions)
}

// checkOrgs 只接受本企业启用的组织编号。
func (e *userEdit) checkOrgs(ctx context.Context, db *ent.Client, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := directorySet(ids); err != nil {
		return err
	}
	// 按租户和状态统一检查全部组织。
	query := db.OrgUnit.Query().Where(orgunit.TenantID(e.TenantID), orgunit.IDIn(ids...),
		orgunit.StatusEQ(orgunit.StatusOn), orgunit.DeletedAtIsNil())
	if e.bookUser() {
		query.Where(orgunit.Or(orgunit.StartAtIsNil(), orgunit.StartAtLTE(e.at)), orgunit.Or(orgunit.EndAtIsNil(), orgunit.EndAtGT(e.at)))
	}
	count, err := query.Count(ctx)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return ErrForbidden
	}
	return nil
}

// checkPositions 每个选定岗位均与用户的本次有效组织集合相符。
func (e *userEdit) checkPositions(ctx context.Context, db *ent.Client, orgs, ids []uint32) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := directorySet(ids); err != nil {
		return err
	}
	// 查询同时取回岗位归属，后续直接校验。
	query := db.Position.Query().Where(position.TenantID(e.TenantID), position.IDIn(ids...),
		position.StatusEQ(position.StatusOn), position.DeletedAtIsNil())
	if e.bookUser() {
		activePositionWindow(query, e.at)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(ids) {
		return ErrForbidden
	}
	return matchPositions(orgs, rows)
}

// matchPositions 岗位不可挂到未选择的部门。
func matchPositions(orgs []uint32, rows []*ent.Position) error {
	for _, r := range rows {
		if !slices.Contains(orgs, orgValue(r.OrgUnitID)) {
			return ErrInvalid
		}
	}
	return nil
}

// checkRoles 角色必须有效、非预设且属于本客户。只可转授本人获准的目录能力。
func (e *userEdit) checkRoles(ctx context.Context, db *ent.Client) error {
	requested := e.Data.RoleIds
	if _, err := directorySet(requested); err != nil {
		return err
	}
	add, remove := omittedIDs(requested, e.current.RoleIds), omittedIDs(e.current.RoleIds, requested)
	// 双向仅判断真实新增或移除，不把未动的旧授权当成本次转授。
	changed := append(add, remove...)
	if err := e.checkProjection(ctx, db, changed); err != nil {
		return err
	}
	if err := e.assignable(ctx, db, add); err != nil {
		return err
	}
	return checkDelegableRoles(ctx, db, e.Operation, changed)
}

// assignable 仅新增项要求启用可授，未改动的原有角色不重写。
func (e *userEdit) assignable(ctx context.Context, db *ent.Client, ids []uint32) error {
	// 不能借角色关联分配预设管理员身份。
	if len(ids) > 0 {
		if err := e.independentMember(ctx, db); err != nil {
			return err
		}
		count, err := tenantRoles(db, e.TenantID).Where(role.IDIn(ids...), role.StatusEQ(role.StatusOn), role.IsProtectedEQ(false)).Count(ctx)
		if err != nil {
			return err
		}
		if count != len(ids) {
			return ErrForbidden
		}
	}
	return nil
}

// checkProjection 与 assignmenttime.Current 同口径，存在分配的成员角色由账套分配服务维护。
func (e *userEdit) checkProjection(ctx context.Context, db *ent.Client, changed []uint32) error {
	if len(changed) == 0 {
		return nil
	}
	ids := make([]int64, len(changed))
	for i, id := range changed {
		ids[i] = int64(id)
	}
	// 仅检查实际差量。跨账套、预约或历史分配均不应被改成通用关系。
	owned, err := db.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(e.TenantID)),
		hcmassignment.MembershipID(int64(e.member)), hcmassignment.RoleIDIn(ids...)).Exist(ctx)
	if err != nil {
		return err
	}
	if owned {
		return ErrInUse
	}
	return nil
}
