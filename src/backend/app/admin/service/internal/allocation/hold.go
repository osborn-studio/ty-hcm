// 缺核准件的新分配只登记申请，原分配、角色投影和成员范围保持不动。
package allocation

import (
	"slices"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"google.golang.org/protobuf/proto"
)

// held 只有新分配可能待核。撤回和角色上限仍立即办理。
func (x *operation) held(in *api.AllocationInput) (bool, error) {
	if in.Action != "ASSIGN" {
		return false, nil
	}
	return grantbasis.Held(x.ctx, x.tx.Client(), x.source(in, 0, 0))
}

// holdRequest 待核申请与正式办理使用同一目标对象和请求号。
func (x *operation) holdRequest(c *api.AllocationConfirm) grantbasis.Hold {
	a := x.actor
	return grantbasis.Hold{Tenant: int64(a.TenantID), Book: a.BookID, Guard: x.guard, Actor: x.principal(),
		Manager: x.catalog.ManagerKey(a.UserID), Object: object(c), Key: c.RequestKey, Digest: digest(c)}
}

// holdDetail 固定本次核算出的业务日期和事实摘要，跨日核准也不会改变范围。
func (x *operation) holdDetail(in *api.AllocationInput) grantbasis.HoldDetail {
	out := proto.Clone(in).(*api.AllocationInput)
	for _, c := range out.Choices {
		first, last := x.dates(c)
		c.DateFrom, c.DateTo = first.Format(time.DateOnly), last.Format(time.DateOnly)
	}
	return grantbasis.HoldDetail{Kind: grantbasis.Assignment, User: x.target.ID, Binding: x.target.BindingID,
		Facts: x.holdFacts(in.RoleId), Scope: out}
}

// holdFacts 只收申请内容、受让身份、角色版本和原分配。企业版本会因无关办理变化，不在其中。
func (x *operation) holdFacts(role uint32) string {
	t := x.target
	return grantbasis.Digest([]any{role, x.view.RoleVersion, slices.Sorted(slices.Values(x.view.AssignmentIDs)),
		t.MembershipID, t.BindingID, t.PersonKey, x.scopes, x.until.UTC(), x.zone.String()})
}

// saveHold 登记申请并推进一次企业版本，不写任何授权。
func (x *operation) saveHold(c *api.AllocationConfirm, in *api.AllocationInput) error {
	h := x.holdRequest(c)
	h.Detail = x.holdDetail(in)
	if err := h.Save(x.ctx, x.tx); err != nil {
		return err
	}
	return x.tx.HcmTenantGuard.UpdateOneID(int64(x.actor.TenantID)).AddVersion(1).Exec(x.ctx)
}

// forecast 缺核准件时预览首行说明确认后仍不生效，原有核对内容不变。
func (x *operation) forecast(in *api.AllocationInput) (*api.AllocationImpact, error) {
	out := x.impact(in)
	held, err := x.held(in)
	if held {
		out.After = append([]string{grantbasis.ErrHeld.Error()}, out.After...)
	}
	return out, err
}
