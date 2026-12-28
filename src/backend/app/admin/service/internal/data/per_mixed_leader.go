// 混件接办复用正式人事经办核权，目录或真实身份不完整时停止派单。
package data

import (
	"context"
	"math"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// mixedLeaderAllowed 在企业锁内按原部门和负责人当前账号代次核验直授、角色和显式拒绝。
func mixedLeaderAllowed(ctx context.Context, tx *ent.Tx, source MixedSource, org uint32) error {
	k, err := mixedLeaderKey(ctx, tx, source)
	if err != nil {
		return errSecret
	}
	team, err := scopeproof.TeamAt(ctx, tx.Client(), k)
	if err != nil || team.Book == nil {
		return errSecret
	}
	// 只有当前绑定且能在原门店办理的负责人可接收待办。
	member := team.Members[k.MembershipID]
	day, err := orgclock.Day(k.At, team.Book.TimeZone)
	if err != nil || member == nil || member.UserID != source.Leader {
		return errSecret
	}
	q := policy.Request{Tenant: source.Tenant, Book: k.BookID, Member: int64(k.MembershipID), At: k.At, Date: day, Actor: member.Person, Action: "entry"}
	if !mixedStoreAllowed(q, team.Catalog, member.Rows, strconv.FormatUint(uint64(org), 10)) {
		return errSecret
	}
	return nil
}

// mixedLeaderKey 按调度时刻唯一定位当前成员，交统一团队投影再次复核。
func mixedLeaderKey(ctx context.Context, tx *ent.Tx, src MixedSource) (scopeproof.Key, error) {
	if src.Tenant > math.MaxUint32 || src.At.IsZero() {
		return scopeproof.Key{}, errSecret
	}
	member, err := tx.Membership.Query().Where(m.TenantID(uint32(src.Tenant)), m.UserID(src.Leader),
		m.StatusEQ(m.StatusActive), m.DeletedAtIsNil(), m.Or(m.StartAtIsNil(), m.StartAtLTE(src.At)), m.Or(m.EndAtIsNil(), m.EndAtGT(src.At))).OnlyID(ctx)
	if err != nil {
		return scopeproof.Key{}, errSecret
	}
	// 不根据人员号猜测账号代次。
	epoch, err := tx.HcmAccountEpoch.Get(ctx, int64(src.Leader))
	if err != nil || epoch.Version <= 0 {
		return scopeproof.Key{}, errSecret
	}
	return scopeproof.Key{TenantID: uint32(src.Tenant), UserID: src.Leader, MembershipID: member, BookID: src.Book, At: src.At, Epoch: epoch.Version}, nil
}

// mixedStoreAllowed 只认同一份经办授权覆盖的门店、节点、状态和字段，不拼接多个角色。
func mixedStoreAllowed(q policy.Request, cat scopecatalog.Catalog, rows []scopeproof.Row, store string) bool {
	for _, it := range cat.Items {
		if it.Resource != "personnel" || it.Action != q.Action {
			continue
		}
		return mixedEntryAllowed(q, it, rows, store)
	}
	return false
}

// mixedEntryAllowed 用正式人事动作目录复核每一条有效授权。
func mixedEntryAllowed(q policy.Request, it scopecatalog.Item, rows []scopeproof.Row, store string) bool {
	profile, err := scopecatalog.NormalizeProfile(it.Profile)
	if err != nil {
		return false
	}
	// TeamAt 已按同一投影排除全部适用的显式拒绝。
	for _, row := range rows {
		if row.ItemID != it.ID || row.Kind != "STORE" || row.Key != store || row.Group != "" {
			continue
		}
		q.Objects = []string{row.ObjectID}
		g := policy.Grant{Tenant: q.Tenant, Book: row.BookID, Member: q.Member, From: q.At, Until: row.Until, First: row.First, Last: row.Last,
			Enabled: true, Menu: it.Resource, Action: it.Action, Flow: profile.Flow, Node: profile.Node, State: profile.States, Fields: profile.Fields, Ceiling: q.Objects, Objects: q.Objects}
		if per.Allows(q, []policy.Grant{g}) {
			return true
		}
	}
	return false
}
