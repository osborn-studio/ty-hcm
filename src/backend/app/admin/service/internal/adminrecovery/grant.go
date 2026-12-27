// 单账套管理授权只追加新事实，不改旧授权和历史事件。
package adminrecovery

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// manage 为受保护系统管理员的固定规则与权限码。
const manage = "hcm:platform:manage"

// bookKey 管理范围必须精确限定为本账套。
func (op *operation) bookKey() string { return strconv.FormatInt(op.BookID, 10) }

// rule 原授权有效时复用其修订，禁止覆盖既有拒绝或延长期限。
func (op *operation) rule(ctx context.Context) error {
	history := op.tx.HcmGrant.Query().Where(hcmgrant.TenantID(int64(op.TenantID)), hcmgrant.BookID(op.BookID), hcmgrant.RuleKey(manage))
	current, err := history.Clone().Where(hcmgrant.ValidFromLTE(op.at), hcmgrant.ValidUntilGT(op.at),
		hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGT(op.at))).Only(ctx)
	// 有效规则由最终覆盖核验统一复核角色、授权形态、目录和期限。
	if err == nil {
		if current.RoleID != int64(op.role) || current.Effect != "ALLOW" || !current.MenuEnabled {
			return ErrForbidden
		}
		op.grant = current
		return nil
	}
	if !ent.IsNotFound(err) {
		return err
	}
	return op.nextRule(ctx, history)
}

// nextRule 原修订过期时追加下一版，仍须有目标账套的管理规则历史。
func (op *operation) nextRule(ctx context.Context, history *ent.HcmGrantQuery) error {
	last, err := history.Order(ent.Desc(hcmgrant.FieldRevisionNo)).First(ctx)
	if err != nil {
		return err
	}
	return op.newRevision(ctx, last.RevisionNo+1)
}

// freshApproval 同一管理范围的既有批准不可作为另一次恢复的复核依据。
func (op *operation) freshApproval(ctx context.Context) error {
	used, err := op.tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(op.TenantID)), hcmassignment.BookID(op.BookID),
		hcmassignment.RoleID(int64(op.role)), hcmassignment.Reason(op.Approval)).Exist(ctx)
	// 初始化和过往恢复的分配均保留批准引用。
	if err != nil {
		return err
	}
	if used {
		return ErrConflict
	}
	return nil
}

// newRevision 复用已存在的唯一平台目录，授权仅开放平台配置。
func (op *operation) newRevision(ctx context.Context, revision int32) error {
	pid, err := op.tx.Permission.Query().Where(permission.Code(manage), permission.StatusEQ(permission.StatusOn), permission.DeletedAtIsNil()).OnlyID(ctx)
	if err != nil {
		return err
	}
	// 不尝试修复菜单、角色关联或权限目录。
	mid, err := op.tx.Menu.Query().Where(menu.Name("Hcm"), menu.Path("/hcm"), menu.StatusEQ(menu.StatusOn), menu.DeletedAtIsNil()).OnlyID(ctx)
	if err != nil {
		return err
	}
	op.grant, err = op.tx.HcmGrant.Create().SetTenantID(int64(op.TenantID)).SetBookID(op.BookID).SetRoleID(int64(op.role)).
		SetRuleKey(manage).SetRevisionNo(revision).SetPermissionID(int64(pid)).SetMenuID(int64(mid)).SetMenuEnabled(true).
		SetEffect("ALLOW").SetResourceCode("hcm.platform").SetActionCode("manage").SetFieldPolicy([]byte("{}")).
		SetStateSet([]byte(`["ENABLED"]`)).SetCeiling([]byte(fmt.Sprintf(`["%d"]`, op.BookID))).
		SetReason(op.Approval).SetValidFrom(op.at).SetValidUntil(op.Until).Save(ctx)
	return err
}

// assign 新分配固定到此次核实过的身份，范围仅覆盖目标账套。
func (op *operation) assign(ctx context.Context) error {
	var binding *int64
	// 只有完成独立登记核验的无绑定首管允许空关联。
	if op.binding > 0 {
		binding = &op.binding
	} else if op.approvalDigest == "" {
		return ErrForbidden
	}
	a, err := op.tx.HcmAssignment.Create().SetTenantID(int64(op.TenantID)).SetBookID(op.BookID).
		SetMembershipID(int64(op.member)).SetRoleID(int64(op.role)).SetNillableBindingID(binding).
		SetAssignedBy(int64(op.UserID)).SetReason(op.Approval).SetValidFrom(op.at).SetValidUntil(op.Until).Save(ctx)
	// 授权修订通过新范围只交给核准账号。
	if err != nil {
		return err
	}
	op.assignment = a
	if err = op.assignScope(ctx); err != nil {
		return err
	}
	return grantbasis.Management(ctx, op.tx, a, op.at)
}

// assignScope 原受控范围和有效期计算对两种核准方式保持一致。
func (op *operation) assignScope(ctx context.Context) error {
	a := op.assignment
	var err error
	op.scope, err = op.tx.HcmMemberScope.Create().SetTenantID(a.TenantID).SetBookID(a.BookID).SetRoleID(a.RoleID).
		SetAssignmentID(a.ID).SetGrantID(op.grant.ID).SetScopeKind("BOOK").SetScopeKey(op.bookKey()).
		SetDateFrom(op.day(op.at)).SetDateTo(op.day(op.Until.Add(-time.Nanosecond))).
		SetValidFrom(op.at).SetValidUntil(op.Until).SetSourceVersion(op.catalog).SetReason(op.Approval).Save(ctx)
	return err
}

// day 按账套时区的日历计算日期列。
func (op *operation) day(t time.Time) time.Time {
	y, m, d := t.In(op.zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// project 写平台角色关联，成员的实际权限仍由分配、授权及范围共同决定。
func (op *operation) project(ctx context.Context) error {
	row, err := op.tx.MembershipRole.Query().Where(membershiprole.TenantID(op.TenantID), membershiprole.RoleID(op.role),
		membershiprole.MembershipID(op.member)).Only(ctx)
	// 新成员只新增一条平台关系。
	if ent.IsNotFound(err) {
		return op.tx.MembershipRole.Create().SetTenantID(op.TenantID).SetRoleID(op.role).SetMembershipID(op.member).
			SetStartAt(op.at).SetEndAt(op.Until).SetStatus(membershiprole.StatusActive).SetAssignedAt(op.at).SetAssignedBy(op.UserID).Exec(ctx)
	}
	if err != nil {
		return err
	}
	// 不覆盖停用、软删除或尚未生效的关系。
	if row.Status != membershiprole.StatusActive || row.DeletedAt != nil ||
		row.StartAt != nil && row.StartAt.After(op.at) {
		return ErrForbidden
	}
	return op.tx.MembershipRole.UpdateOneID(row.ID).SetStartAt(op.at).SetEndAt(op.Until).SetAssignedAt(op.at).
		SetAssignedBy(op.UserID).Exec(ctx)
}

// isolated 平台投影为跨账套唯一行，禁止一次恢复顺带激活或截断其他账套、预约分配。
func (op *operation) isolated(ctx context.Context) error {
	other, err := op.tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(op.TenantID)),
		hcmassignment.MembershipID(int64(op.member)), hcmassignment.RoleID(int64(op.role)), hcmassignment.IDNEQ(op.assignment.ID),
		hcmassignment.ValidUntilGT(op.at), hcmassignment.Or(hcmassignment.RevokedAtIsNil(), hcmassignment.RevokedAtGT(op.at))).Exist(ctx)
	if err != nil {
		return err
	}
	// 尚有有效或预约的同成员管理分配，必须保持原有授权边界。
	if other {
		return ErrConflict
	}
	return nil
}
