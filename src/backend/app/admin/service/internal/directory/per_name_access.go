// 同名核对的授权复用当前登录、核查来源和接手时的实际候选门店判定。
package directory

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// NameViews 从本次登录构造 0021 同名查阅，核对提交也必须用同一来源重新授权。
func (a OriginalAccess) NameViews(q NameReview) NameOriginals {
	store := a.Store
	store.Session = a.Workflow.Editor.Actor
	v := NameOriginals{Review: q, Store: store}
	v.Authorize = func(ctx context.Context, tx *ent.Tx, r per.ViewRoute, _ per.OriginalSet) (per.ViewGrant, error) {
		found, err := v.source(ctx, tx.Client())
		if err != nil {
			return per.ViewGrant{}, err
		}
		if found.Docket.Kind != "ENTRY" {
			in := data.NameSourceInput{Review: found.Row, Docket: found.Docket, Store: store, At: q.Operator.At, Command: q.Command}
			return in.SourceGrant(ctx, tx, found.Source, r)
		}
		// 入职单仍按原核准目录和门店范围实时授权。
		t, err := a.materialTicket(ctx, tx, r.Case)
		if err != nil || t.owners == nil || t.row.ID != r.Revision || t.me.BindingID != r.Binding {
			return per.ViewGrant{}, ErrForbidden
		}
		return t.nameGrant(q, r)
	}
	return v
}

// nameGrant 池内的单一来源必须仍覆盖完整候选组，不能继承旧授权或给直接来源添代理。
func (t *approvalTicket) nameGrant(q NameReview, r per.ViewRoute) (per.ViewGrant, error) {
	return t.nameGrantFrom(q, r, t.nameCoverage(q))
}

// nameGrantFrom 单笔和批量核对使用同一池行、来源摘要和资格截止规则。
func (t *approvalTicket) nameGrantFrom(q NameReview, r per.ViewRoute, sources []perstore.NameSource) (per.ViewGrant, error) {
	if q.Command.Check.Grant.Principal != "" {
		return per.ViewGrant{}, ErrForbidden
	}
	for _, s := range sources {
		if s.Source != q.Source.Key || s.Digest != q.Source.Basis {
			continue
		}
		g := per.ViewGrant{Route: r, Member: int64(s.Actor.MemberID), Source: s.Source, Group: q.Command.Set.Digest(), Qualification: t.Guard,
			Scope: orgDigest(s, q.Source.Pool, q.Source.Version, t.Actor.Epoch, t.team.Catalog.Version), Allowed: true}
		// 到期的同一瞬间不能复用尚未关闭的池行。
		for _, grant := range t.me.Rows {
			if fmt.Sprintf("direct:%d:grant:%d", grant.DirectID, grant.GrantID) == g.Source {
				boundGrant(&g, grant.Until)
			}
		}
		return g, nil
	}
	return per.ViewGrant{}, ErrForbidden
}

// nameCoverage 与先前的接手重派相同，跨店和已归并的候选也要核权。
func (t *approvalTicket) nameCoverage(q NameReview) []perstore.NameSource {
	var ids []int64
	for _, v := range q.Command.Set.Rows {
		ids = append(ids, v.ID)
	}
	rows, err := t.Tx.HcmPerPerson.Query().Where(p.TenantID(t.row.TenantID), p.IDIn(ids...)).All(t.ctx)
	if err != nil || len(rows) == 0 || len(rows) != len(ids) {
		return nil
	}
	op := perstore.Takeover{Next: workActor(t.me)}
	if t.candidateStores(&op, rows) != nil {
		return nil
	}
	return t.scopedNameSources(t.me, op.Stores)
}
