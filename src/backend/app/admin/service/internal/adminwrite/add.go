// 增设管理员复用既有管理授权，不创建角色、授权或业务权限。
package adminwrite

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// add 增设与当前人员绑定固定的管理分配和本账套范围。
func (c change) add(ctx context.Context) error {
	// 仅使用已有授权。
	g, err := c.grant(ctx)
	if err != nil {
		return err
	}
	// 以经办人和实际受让成员形成新的历史行。
	a, err := c.tx.HcmAssignment.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetRoleID(g.RoleID).
		SetMembershipID(int64(c.Target.MembershipID)).SetAssignedBy(int64(c.Actor.UserID)).SetBindingID(c.Target.BindingID).
		SetValidFrom(c.From).SetValidUntil(c.Until).SetReason(c.Reason).Save(ctx)
	if err != nil {
		return err
	}
	// 范围必须同时挂接同一授权和分配。
	if err = c.writeScope(ctx, g, a.ID); err != nil {
		return err
	}
	if err = grantbasis.Management(ctx, c.tx, a, c.Now); err != nil {
		return err
	}
	return c.link(ctx)
}

// grant 单项管理授权须当前有效且完整覆盖申请时段，不拼接多次修订。
func (c change) grant(ctx context.Context) (*ent.HcmGrant, error) {
	// 活跃或已预约的管理分配尚未退出时禁止增设。
	if err := c.conflict(ctx); err != nil {
		return nil, err
	}
	// 仅可使用同一个本账套管理授权修订。
	g, err := c.tx.HcmGrant.Query().Where(hcmgrant.TenantID(int64(c.Actor.TenantID)), hcmgrant.BookID(c.Actor.BookID),
		hcmgrant.RoleID(int64(c.roleID)), hcmgrant.RuleKey("hcm:platform:manage"), hcmgrant.ResourceCode("hcm.platform"),
		hcmgrant.ActionCode("manage"), hcmgrant.MenuEnabled(true), hcmgrant.Effect("ALLOW"), hcmgrant.ValidFromLTE(c.Now),
		hcmgrant.ValidUntilGTE(c.Until), hcmgrant.Or(hcmgrant.RevokedAtIsNil(), hcmgrant.RevokedAtGTE(c.Until))).Only(ctx)
	// 缺少唯一完整授权时不允许增设。
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, roles.ErrForbidden
	}
	return g, err
}

// writeScope 业务日期以账套当地自然日为准，截止当刻不计入最后一天。
func (c change) writeScope(ctx context.Context, g *ent.HcmGrant, assignment int64) error {
	b, err := c.tx.HcmBook.Query().Where(hcmbook.ID(g.BookID), hcmbook.TenantID(g.TenantID), hcmbook.Status("ENABLED")).Only(ctx)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(b.TimeZone)
	if err != nil || b.TimeZone == "" || b.TimeZone == "Local" {
		return roles.ErrForbidden
	}
	// 只引用单项授权及其版本，不扩大对象、下级或工资组。
	source := fmt.Sprintf("admin:grant:%d:v%d", g.ID, g.Version)
	return c.tx.HcmMemberScope.Create().SetTenantID(g.TenantID).SetBookID(g.BookID).SetRoleID(g.RoleID).
		SetAssignmentID(assignment).SetGrantID(g.ID).SetScopeKind("BOOK").SetScopeKey(c.scope().Key).
		SetSourceVersion(source).SetReason(c.Reason).SetValidFrom(c.From).SetValidUntil(c.Until).
		SetDateFrom(day(c.From.In(loc))).SetDateTo(day(c.Until.Add(-time.Nanosecond).In(loc))).Exec(ctx)
}

// day 将当地日历转换为不携带时区偏移的数据库日期。
func day(at time.Time) time.Time {
	return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.UTC)
}
