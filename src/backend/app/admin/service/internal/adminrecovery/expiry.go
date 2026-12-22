// 使用原受保护职责的初始化事件定位同一笔原始授权，禁止从被撤销或失效的关联恢复。
package adminrecovery

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
)

// originalRef 只读初始化审计中稳定的业务标识。
type originalRef struct {
	ID int64 `json:"id"` // 初始记录编号
}

// initial 复用原初始化事件的公开关联字段，不按名称或最新一条授权猜测首管。
type initial struct {
	Evidence   string      `json:"evidence"`   // 开通依据
	Binding    *int64      `json:"bindingId"`  // 原绑定，首管独立登记时为空
	Role       originalRef `json:"role"`       // 系统管理员角色
	Assignment originalRef `json:"assignment"` // 原始分配
	Grant      originalRef `json:"grant"`      // 管理授权
	Scope      originalRef `json:"scope"`      // 账套范围
}

// initialEvidence 首管身份、开通依据和原始授权需与保留的唯一初始化事件一致。
func (op *operation) initialEvidence(ctx context.Context, evidence string) error {
	event, err := op.tx.HcmEvent.Query().Where(hcmevent.TenantID(int64(op.TenantID)), hcmevent.BookID(op.BookID),
		hcmevent.EventCode("ADMIN_INITIALIZED"), hcmevent.Outcome("COMPLETED"), hcmevent.ObjectKey("book:"+op.bookKey())).Only(ctx)
	var original initial
	if err != nil || json.Unmarshal(event.Details, &original) != nil || original.Evidence != evidence ||
		original.Binding != nil || original.Role.ID != int64(op.role) {
		return ErrForbidden
	}
	// 主动撤销、尚未自然到期或已经挂接人员的原授权不符合独立登记恢复条件。
	if err = op.expiredAssignment(ctx, original); err != nil {
		return err
	}
	return op.originalScope(ctx, original)
}

// expiredAssignment 原始受任成员和核准账号均不可变，不以当前无人可管代替自然到期。
func (op *operation) expiredAssignment(ctx context.Context, r initial) error {
	ok, err := op.tx.HcmAssignment.Query().Where(hcmassignment.ID(r.Assignment.ID), hcmassignment.TenantID(int64(op.TenantID)),
		hcmassignment.BookID(op.BookID), hcmassignment.MembershipID(int64(op.member)), hcmassignment.RoleID(r.Role.ID),
		hcmassignment.AssignedBy(int64(op.UserID)), hcmassignment.Reason(r.Evidence), hcmassignment.BindingIDIsNil(),
		hcmassignment.RevokedAtIsNil(), hcmassignment.ValidUntilLTE(op.at)).Exist(ctx)
	if err != nil || !ok {
		return ErrForbidden
	}
	// 若该成员同账套管理权后来被明确撤回，不能借早先一次自然到期恢复。
	revoked, err := op.tx.HcmAssignment.Query().Where(hcmassignment.TenantID(int64(op.TenantID)), hcmassignment.BookID(op.BookID),
		hcmassignment.MembershipID(int64(op.member)), hcmassignment.RoleID(r.Role.ID), hcmassignment.RevokedAtNotNil()).Exist(ctx)
	if err != nil || revoked {
		return ErrForbidden
	}
	return nil
}

// originalScope 核验原管理规则和账套范围，不接受其他职责、其他账套或已撤销的批准。
func (op *operation) originalScope(ctx context.Context, r initial) error {
	ok, err := op.tx.HcmGrant.Query().Where(hcmgrant.ID(r.Grant.ID), hcmgrant.TenantID(int64(op.TenantID)), hcmgrant.BookID(op.BookID),
		hcmgrant.RoleID(r.Role.ID), hcmgrant.RuleKey(manage), hcmgrant.Effect("ALLOW"), hcmgrant.MenuEnabled(true),
		hcmgrant.Reason(r.Evidence), hcmgrant.RevokedAtIsNil()).Exist(ctx)
	if err != nil || !ok {
		return ErrForbidden
	}
	// 原持有的是本账套管理范围，不包括下级或工资组。
	ok, err = op.tx.HcmMemberScope.Query().Where(hcmmemberscope.ID(r.Scope.ID), hcmmemberscope.TenantID(int64(op.TenantID)),
		hcmmemberscope.BookID(op.BookID), hcmmemberscope.RoleID(r.Role.ID), hcmmemberscope.AssignmentID(r.Assignment.ID),
		hcmmemberscope.GrantID(r.Grant.ID), hcmmemberscope.ScopeKind("BOOK"), hcmmemberscope.ScopeKey(op.bookKey()),
		hcmmemberscope.IncludeChildren(false), hcmmemberscope.GroupKeyIsNil(), hcmmemberscope.RevokedAtIsNil(),
		hcmmemberscope.ValidUntilLTE(op.at)).Exist(ctx)
	if err != nil || !ok {
		return ErrForbidden
	}
	return nil
}
