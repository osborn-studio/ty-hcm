package directory

import (
	"context"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/grantbasis"
)

// holdRequest 待核申请沿用个人授权的目标、请求号和内容摘要。
func (x *directRequest) holdRequest() grantbasis.Hold {
	a := x.Actor
	return grantbasis.Hold{Tenant: int64(a.TenantID), Book: a.BookID, Guard: x.Guard, Key: x.in.RequestKey,
		Actor: grantbasis.HoldActor(a.UserID, a.MembershipID, a.Epoch), Manager: x.grants.Catalog.ManagerKey(a.UserID),
		Object: x.targetRef(), Digest: orgDigest(x.in)}
}

// priorHold 同一请求已存为待核时返回没有编号的回执，不重复登记。
func (x *directRequest) priorHold(ctx context.Context) error {
	done, err := x.holdRequest().Prior(ctx, x.Tx.Client())
	if err != nil || !done {
		return err
	}
	// 已受理的请求号不能再用于新的预览。
	if !x.write {
		return ErrConflict
	}
	x.receipt = &api.DirectReceipt{}
	return nil
}

// holdDirect 只登记申请，企业版本已由确认步骤推进。
func (x *directRequest) holdDirect(ctx context.Context) error {
	pinned, facts, err := x.grants.Hold(x.in)
	if err != nil {
		return err
	}
	h := x.holdRequest()
	h.Detail = grantbasis.HoldDetail{Kind: grantbasis.Direct, User: x.id, Binding: x.target.BindingID, Facts: facts, Direct: pinned}
	return h.Save(ctx, x.Tx)
}
