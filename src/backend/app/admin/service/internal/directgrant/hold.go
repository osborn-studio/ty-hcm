package directgrant

import (
	"context"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
	"google.golang.org/protobuf/proto"
)

// held 明确拒绝只收紧权限，立即生效。其余新授权缺核准件时只能先存申请。
func (c change) held(ctx context.Context, tx *ent.Tx) (bool, error) {
	if c.Approved || c.effect != "ALLOW" {
		return false, nil
	}
	// 受让人按锁内绑定取得，核准件须指向同一自然人。
	b, err := tx.HcmPersonBinding.Get(ctx, c.Binding)
	if err != nil {
		return false, err
	}
	g := grantbasis.Grant{Tenant: int64(c.Actor.TenantID), Book: c.Actor.BookID, Kind: grantbasis.Direct,
		Person: b.PersonKey, Intent: grantbasis.Intent(c.input)}
	return grantbasis.Held(ctx, tx.Client(), g)
}

// place 缺核准件时只算影响，不写授权。
func (c change) place(ctx context.Context, tx *ent.Tx) (*ent.HcmDirectGrant, error) {
	held, err := c.held(ctx, tx)
	if err != nil {
		return nil, err
	}
	if held {
		return c.draft(), nil
	}
	return c.insert(ctx, tx)
}

// draft 只供计算影响，没有编号，也不落库。
func (c change) draft() *ent.HcmDirectGrant {
	row := &ent.HcmDirectGrant{Effect: c.effect, ValidUntil: c.end}
	if p := c.item.Profile; p != nil && p.Flow != "" {
		row.NodeCode = &p.Node
	}
	return row
}

// Hold 固定申请的业务日期并返回事实摘要。核准时重新计算，任何一项不同都不能生效。
func (x Context) Hold(q *api.DirectChange) (*api.DirectChange, string, error) {
	c := change{Context: x, input: q, effect: "ALLOW"}
	c.item, c.obj = x.resolve(q.ItemId, q.ObjectId)
	if c.obj.ID == "" {
		return nil, "", roles.ErrForbidden
	}
	if err := c.window(); err != nil {
		return nil, "", err
	}
	out := proto.Clone(q).(*api.DirectChange)
	out.DateFrom, out.DateTo = c.first.Format(time.DateOnly), c.last.Format(time.DateOnly)
	// 事项只取自身条件，同一事项下其他对象的增减与本申请无关。
	item := c.item
	item.Objects = nil
	return out, grantbasis.Digest([]any{x.Target, x.Membership, x.Binding, x.Catalog.Version, item, c.obj,
		stamp(c.end), out.DateFrom, out.DateTo, x.Zone}), nil
}
