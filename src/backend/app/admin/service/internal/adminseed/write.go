// 账套、管理授权、角色分配和成员管理范围的写入。结构固定，不涉及流程和业务数据。
package adminseed

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// 管理域授权的稳定编号。
const (
	ruleKey      = "hcm:platform:manage" // 管理授权规则编号
	resourceCode = "hcm.platform"        // 平台管理资源
	actionCode   = "manage"              // 平台管理动作
)

// newBook 以显式编号、名称和时区建立启用的账套。
func (s *seeding) newBook(ctx context.Context) error {
	in := s.in
	book, err := s.tx.HcmBook.Create().SetTenantID(int64(in.TenantID)).SetCode(in.Code).SetName(in.Name).
		SetStatus("ENABLED").SetTimeZone(in.TimeZone).Save(ctx)
	s.book = book
	return err
}

// authorize 建立平台目录关联、管理授权、角色分配和等于该账套的管理范围。
func (s *seeding) authorize(ctx context.Context) error {
	cat, err := s.linkCatalog(ctx)
	// 目录不可用时不能写入悬空授权。
	if err != nil {
		return err
	}
	g, err := s.newGrant(ctx, cat)
	// 授权失败时不写分配。
	if err != nil {
		return err
	}
	a, err := s.newAssignment(ctx)
	// 分配失败时不写范围。
	if err != nil {
		return err
	}
	sc, err := s.newScope(ctx, g.ID, a.ID)
	// 三项授权数据必须全部建立。
	if err != nil {
		return err
	}
	s.grant, s.assignment, s.scope = g, a, sc
	return grantbasis.Management(ctx, s.tx, a, s.now)
}

// newGrant 写入单项管理授权：菜单启用、允许、无字段和流程条件，上限等于本账套。
func (s *seeding) newGrant(ctx context.Context, cat catalog) (*ent.HcmGrant, error) {
	in := s.in
	return s.tx.HcmGrant.Create().SetTenantID(int64(in.TenantID)).SetBookID(s.book.ID).SetRoleID(int64(in.RoleID)).
		SetRuleKey(ruleKey).SetPermissionID(int64(cat.permission)).SetMenuID(int64(cat.menu)).SetMenuEnabled(true).
		SetEffect("ALLOW").SetResourceCode(resourceCode).SetActionCode(actionCode).
		SetFieldPolicy([]byte("{}")).SetStateSet([]byte(`["ENABLED"]`)).
		SetCeiling([]byte(`["` + bookKey(s.book.ID) + `"]`)).SetReason(in.Evidence).
		SetValidFrom(in.From).SetValidUntil(in.Until).Save(ctx)
}

// newAssignment 把输入指定的成员分配到本企业管理员角色，记录实际分配人，有当前人员关联时固定该次关联。
func (s *seeding) newAssignment(ctx context.Context) (*ent.HcmAssignment, error) {
	in := s.in
	binding, err := s.currentBinding(ctx)
	// 人员关联读取失败时不猜测。
	if err != nil {
		return nil, err
	}
	return s.tx.HcmAssignment.Create().SetTenantID(int64(in.TenantID)).SetBookID(s.book.ID).
		SetMembershipID(int64(in.MembershipID)).SetRoleID(int64(in.RoleID)).SetAssignedBy(s.assignedBy()).
		SetNillableBindingID(binding).SetReason(in.Evidence).
		SetValidFrom(in.From).SetValidUntil(in.Until).Save(ctx)
}

// currentBinding 返回账号当前的人员关联。没有绑定时不关联，账号按受控管理身份只做基础配置。
func (s *seeding) currentBinding(ctx context.Context) (*int64, error) {
	binding, err := s.tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(s.in.UserID)),
		hcmpersonbinding.EndedAtIsNil()).Select(hcmpersonbinding.FieldID, hcmpersonbinding.FieldBoundAt).Only(ctx)
	// 无人员绑定是允许的受控初始状态。
	if ent.IsNotFound(err) {
		return nil, nil
	}
	// 已有绑定却无法确认时不得默默写成空绑定。
	if err != nil {
		return nil, err
	}
	// 未生效的预约不能转成首管权限，也不得按无绑定绕过批准。
	if binding.BoundAt.After(s.now) {
		return nil, ErrForbidden
	}
	return &binding.ID, nil
}

// newScope 写入成员管理范围：范围类型为账套，键为十进制账套标识，不含下级和工资组。
func (s *seeding) newScope(ctx context.Context, grantID, assignmentID int64) (*ent.HcmMemberScope, error) {
	in, id := s.in, s.book.ID
	from, to := businessDays(in, s.loc)
	return s.tx.HcmMemberScope.Create().SetTenantID(int64(in.TenantID)).SetBookID(id).
		SetAssignmentID(assignmentID).SetGrantID(grantID).SetRoleID(int64(in.RoleID)).
		SetScopeKind("BOOK").SetScopeKey(bookKey(id)).SetSourceVersion(sourceVersion(s.profile)).SetReason(in.Evidence).
		SetDateFrom(from).SetDateTo(to).SetValidFrom(in.From).SetValidUntil(in.Until).Save(ctx)
}

// sourceVersion 范围来源版本取自已核验的管理员预设及其版本。
func sourceVersion(p *ent.HcmRoleProfile) string {
	return fmt.Sprintf("adminseed:role:%d:v%d", p.ID, p.Version)
}

// bookKey 返回账套标识的十进制字符串，即管理范围的稳定键。
func bookKey(id int64) string {
	return strconv.FormatInt(id, 10)
}

// businessDays 业务日按账套的 IANA 时区换算后取当地日历日，终点不含故取终点前一瞬间。
// 传入时刻可以带任意时区（含 UTC），不得按其自带时区直接截取日期。
func businessDays(in Input, loc *time.Location) (time.Time, time.Time) {
	// 先换算到账套时区，再读取当地日历日。
	return dayOf(in.From.In(loc)), dayOf(in.Until.Add(-time.Nanosecond).In(loc))
}

// dayOf 以 UTC 零点表示换算后时刻所在的自然日，供 date 列存储，不携带任何时区偏移。
func dayOf(t time.Time) time.Time {
	// 只取换算后的年月日，时分秒和原时区偏移一律丢弃。
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
