// 启用名单按原单经办上下文选择同名核对人，复用统一回避和候选门店范围。
package directory

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// openingNameAdapter 将名单密封资料和同名任务的实时授权连到同一来源。
type openingNameAdapter struct {
	data.OpeningNameSource // 名单候选、证件标记和原件
}

// init 仅注册启用名单，入职和其他来源继续各自核权。
func init() {
	if err := data.RegisterNameSource("REVIEW", openingNameAdapter{}); err != nil {
		panic(err)
	}
}

// openingNameDay 启用名单没有到岗日，派发和查看均按当前账套日核权。
func (t *approvalTicket) openingNameDay() error {
	day, err := orgclock.Day(t.Now, t.team.Book.TimeZone)
	if err != nil {
		return err
	}
	t.body.Data.ArrivalDate = &day
	return nil
}

// NameViewGrant 重新核实登录、账号代次和绑定，不能借用其他人的派发资格。
func (openingNameAdapter) NameViewGrant(ctx context.Context, tx *ent.Tx, in data.NameSourceInput, r per.ViewRoute) (per.ViewGrant, error) {
	a := in.Store.Session
	snap, err := materialSnapshot(ctx, tx, r.Tenant)
	if err != nil {
		return per.ViewGrant{}, err
	}
	key := scopeproof.Key{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, Choice: a.Choice, At: snap.Now}
	team, err := scopeproof.TeamAt(ctx, tx.Client(), key)
	if err != nil {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	// 与实际派发的自然人、实名绑定逐项对应。
	x := &workSession{ctx: ctx, team: team, me: team.Members[a.MembershipID], Editor: roles.Editor{Tx: tx, Actor: a, AccountSnapshot: snap}}
	if x.me == nil || x.me.BindingID != r.Binding || x.me.Person != in.Command.Check.Grant.Actor {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	return x.openingNameGrant(in, r)
}

// openingNameGrant 按本代池行重查核对人、范围及原单，失权或换代均拒绝。
func (x *workSession) openingNameGrant(in data.NameSourceInput, r per.ViewRoute) (per.ViewGrant, error) {
	pool, err := x.Tx.HcmPerTaskPool.Get(x.ctx, r.Pool)
	if err != nil || in.Docket.Kind != "REVIEW" || in.Docket.Stage != "REVIEW" {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	q := NameReview{Command: in.Command, Source: data.ReviewSource{Pool: pool.ID, Version: pool.Version, Key: pool.SourceKey, Basis: pool.BasisDigest}}
	if err = q.Source.Require(x.ctx, x.Tx, r.Tenant, q.claim()); err != nil {
		return per.ViewGrant{}, err
	}
	// 复用共用核对入口的全组门店及单一授权判断。
	t, err := dispatchTicket(x.ctx, x.Tx, x, data.NameDispatch{Docket: in.Docket, Set: q.Command.Set, At: x.Now})
	if err != nil || !(openingNameAdapter{}).openingQueueScope(t) {
		return per.ViewGrant{}, roles.ErrForbidden
	}
	return t.nameGrant(q, r)
}

// DispatchOpeningNameReviewers 只在原单锁内重读现任经办和整组候选来源。
func DispatchOpeningNameReviewers(ctx context.Context, tx *ent.Tx, in data.NameDispatch) ([]perstore.NameSource, error) {
	if tx == nil || in.Docket == nil || in.Docket.OwnerMember <= 0 || len(in.Set.Rows) == 0 {
		return nil, nil
	}
	owner, err := dispatchOwner(ctx, tx, in.Docket)
	if err != nil || owner == nil {
		return nil, err
	}
	// 按现任账号的当前代和成员范围建立会话，失权时不派默认处理人。
	x, err := dispatchSession(ctx, tx, in, owner)
	if err != nil || x == nil {
		return nil, err
	}
	t, err := dispatchTicket(ctx, tx, x, in)
	if err != nil {
		return nil, err
	}
	if err = t.openingNameDay(); err != nil {
		return nil, err
	}
	return dispatchSources(ctx, tx, t, in)
}

// openingQueueScope 列表与逐件核权使用同一待办状态、当日和当前版约束。
func (openingNameAdapter) openingQueueScope(t *approvalTicket) bool {
	d := t.owners.docket
	return d.Kind == "REVIEW" && d.Stage == "REVIEW" && t.row.ApprovalState == "PENDING" && t.record.CurrentNo == t.row.RevisionNo && t.openingNameDay() == nil
}
