// Package directgrant 在已经核准的账套与身份事务中维护独立的个人授权，不创建角色。
package directgrant

import (
	"context"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// Context 账号、版本、选账和管理资格由外层复核，不能采用客户端提供的快照。
type Context struct {
	Actor      roles.Actor           // 锁内核准的管理人
	Target     int64                 // 目标账号
	Membership int64                 // 目标成员
	Binding    int64                 // 绑定版本
	Now        time.Time             // 数据库核验时刻
	Zone       string                // 账套时区
	Catalog    scopecatalog.Catalog  // 受控可转授目录
	Orgs       *orgscope.View        // 当期组织与人员边界
	Records    []*ent.HcmDirectGrant // 该成员在本账的记录
	Approved   bool                  // 第二位管理员已核准本次申请
}

// change 使用同一受控事项和一个对象产生全部授权字段。
type change struct {
	term                        // 约定时段
	Context                     // 管理上下文
	input   *api.DirectChange   // 申请原文
	item    scopecatalog.Item   // 已核准事项
	obj     scopecatalog.Object // 上限内唯一对象
	effect  string              // 允许或拒绝
}

// Change 预览和确认共用本次写入，事务、审计和幂等均由调用者处理。回执编号为零表示授权待核，没有写入。
func (x Context) Change(ctx context.Context, tx *ent.Tx, q *api.DirectChange) (*api.DirectImpact, *api.DirectReceipt, error) {
	if ctx == nil || tx == nil || q == nil {
		return nil, nil, roles.ErrInvalid
	}
	c := change{Context: x, input: q, effect: "ALLOW"}
	row, err := c.apply(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	impact, err := c.impact(ctx, tx, row)
	if err != nil {
		return nil, nil, err
	}
	return impact, &api.DirectReceipt{Id: row.ID, Version: row.Version}, nil
}

// resolve 仅在同一核准事项中查找明确的对象编号。
func (x Context) resolve(item, object string) (scopecatalog.Item, scopecatalog.Object) {
	for _, it := range x.Catalog.Items {
		if it.ID != item {
			continue
		}
		for _, o := range it.Objects {
			if o.ID == object {
				return it, o
			}
		}
	}
	return scopecatalog.Item{}, scopecatalog.Object{}
}

// List 只按管理上下文中的当前身份回读。
func (x Context) List() []*api.DirectRecord {
	var list []*api.DirectRecord
	for _, r := range x.Records {
		it, o := x.resolve(r.ItemID, r.ObjectID)
		list = append(list, &api.DirectRecord{Id: r.ID, Version: r.Version, Effect: r.Effect, ItemId: r.ItemID, ObjectId: r.ObjectID,
			ItemName: it.Name, ObjectName: o.Name, From: stamp(r.ValidFrom), Until: stamp(r.ValidUntil),
			DateFrom: r.DateFrom.Format(time.DateOnly), DateTo: r.DateTo.Format(time.DateOnly), Reason: r.Reason, Status: x.status(r)})
		rec := list[len(list)-1]
		if r.RevokedAt != nil {
			rec.RevokedAt = stamp(*r.RevokedAt)
		}
		if r.RevokeReason != nil {
			rec.RevokeReason = *r.RevokeReason
		}
	}
	return list
}

// stamp 时刻统一以 UTC 表示，不抹去数据库保存的小数秒。
func stamp(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }
