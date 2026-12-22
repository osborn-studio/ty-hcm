package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accesscase"
	"go-wind-admin/app/admin/service/internal/roletemplate"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"time"
)

// ReadAccess 只为有经办权限的当前企业用户展示可转授事项。
func (u UserEditor) ReadAccess(ctx context.Context, id uint32) (*api.AccessPanel, error) {
	x := accessAdmin{user: u, id: id}
	var out *api.AccessPanel
	err := x.run(ctx, false, func(ctx context.Context) error {
		p, err := x.panel(ctx)
		if err != nil {
			return err
		}
		cases, err := accesscase.Load(u.Actor.TenantID, u.Actor.BookID)
		if err != nil {
			return err
		}
		for _, c := range cases {
			if x.offered(c) {
				p.Cases = append(p.Cases, c.View())
			}
		}
		out = p
		return nil
	})
	return out, err
}

// offered 审批材料中的其他范围不得作为管理员的可模拟数据。
func (x *accessAdmin) offered(c accesscase.Case) bool {
	for _, it := range x.grants.Catalog.Items {
		if it.ID != c.ItemID {
			continue
		}
		for _, o := range it.Objects {
			if o.ID == c.ObjectID {
				return true
			}
		}
	}
	return false
}

// targetKey 业务身份与操作者分离，不改变管理员登录和选账。
func (x *accessAdmin) targetKey(at time.Time) scopeproof.Key {
	return scopeproof.Key{BookID: x.Actor.BookID, TenantID: x.Actor.TenantID, UserID: x.id, MembershipID: x.target.MembershipID, Epoch: x.target.Epoch, At: at}
}

// panel 回读所有原记录及当下能生效的来源，后者包括角色上限的交集。
func (x *accessAdmin) panel(ctx context.Context) (*api.AccessPanel, error) {
	if err := x.records(ctx); err != nil {
		return nil, err
	}
	check, err := scopeproof.Inspect(ctx, x.Tx.Client(), x.targetKey(x.Now), x.grants.Catalog)
	if err != nil {
		return nil, err
	}
	p := &api.AccessPanel{UserId: x.id, BookId: fmt.Sprint(x.Actor.BookID), GuardVersion: x.Guard, TimeZone: x.grants.Zone,
		Catalog: roletemplate.Catalog(x.grants.Catalog), Direct: x.grants.List()}
	for _, r := range check.Rows {
		if o := accesscase.Origin(r); o != nil {
			p.Current = append(p.Current, o)
		}
	}
	p.Revision = x.revision(p)
	return p, nil
}
