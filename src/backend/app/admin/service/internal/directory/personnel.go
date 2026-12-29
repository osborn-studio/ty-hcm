// 人员能力查询使用与个人授权相同的选账、授权修订和身份复核规则。
package directory

import (
	"context"
	"sort"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	// 会话与现有授权模块共同提供可信上下文。
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/policy"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// personnelRead 固定同一事务中的授权目录与实际个人范围。
type personnelRead struct {
	db    *ent.Client           // 当前事务
	q     policy.Request        // 可信身份和业务日
	cat   scopecatalog.Catalog  // 当前目录
	proof scopeproof.Inspection // 已核范围
}

// Personnel 对外只展示能力摘要。
func (s SelfAccess) Personnel(ctx context.Context) (*api.PersonnelCapabilitiesReply, error) {
	return readPersonnel(ctx, s, func(ctx context.Context, r personnelRead) (*api.PersonnelCapabilitiesReply, error) {
		return r.listCapabilities(ctx)
	})
}

// PersonnelEntry 在同一次已核选账和目录快照中追加名册入口提示。
func (s SelfAccess) PersonnelEntry(ctx context.Context) (*api.PersonnelCapabilitiesReply, error) {
	return readPersonnel(ctx, s, func(ctx context.Context, r personnelRead) (*api.PersonnelCapabilitiesReply, error) {
		entries := r.entryScopes()
		out, err := r.listCapabilities(ctx)
		// 受限组不进通用项，仅在专用项完整且通用集合为空时允许单独返回。
		if err == roles.ErrForbidden && len(entries) > 0 {
			out = &api.PersonnelCapabilitiesReply{}
		} else if err != nil {
			return nil, err
		}
		// 布尔值必须显式序列化，即使整店未受工资组限制。
		for _, e := range entries {
			out.RosterEntries = append(out.RosterEntries, &api.PersonnelRosterEntry{Action: "roster",
				ObjectId: e.object, GroupRestricted: &e.restricted, Until: e.until.Format(time.RFC3339Nano)})
		}
		return out, nil
	})
}

// readPersonnel 在核准范围内完成业务读取，提交失败或选账变化时丢弃结果。
func readPersonnel[T any](ctx context.Context, s SelfAccess, read func(context.Context, personnelRead) (*T, error)) (*T, error) {
	a := s.User
	// 拒绝还未完成选账的会话。
	if !a.SelectionEnabled || !a.ContextCurrent() || a.MembershipID == 0 {
		return nil, roles.ErrForbidden
	}
	actor := roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, BookID: a.BookID, Choice: a.Choice}
	var out *T
	// 共享企业锁后取业务日，所有数据依赖使用同一事务。
	err := s.Store.WithSubject(ctx, actor, func(ctx context.Context, tx *ent.Tx, now time.Time) error {
		r, err := s.personnelSnapshot(ctx, tx.Client(), now)
		if err != nil {
			return err
		}
		out, err = read(ctx, r)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// personnelSnapshot 在一个事务中固定当天、自然人和授权目录。
func (s SelfAccess) personnelSnapshot(ctx context.Context, db *ent.Client, now time.Time) (r personnelRead, err error) {
	r.db = db
	// 先重新核对企业账号和当前选择。
	if err = identity.RecheckBook(ctx, db, s.User); err != nil {
		return r, err
	}
	if r.q, err = s.personnelPrincipal(ctx, db, now); err != nil {
		return r, err
	}
	// 缺少独立核准的目录不能授予任何动作。
	a := s.User
	if r.cat, err = scopecatalog.Load(a.TenantID, a.BookID); err != nil {
		return r, err
	}
	if r.cat.Version == "" {
		return r, roles.ErrForbidden
	}
	key := scopeproof.Key{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, BookID: a.BookID, Choice: a.Choice, At: now}
	r.proof, err = scopeproof.Inspect(ctx, db, key, r.cat)
	return r, err
}

// personnelPrincipal 仅允许一条有效自然人绑定，业务日期使用当前账套时区。
func (s SelfAccess) personnelPrincipal(ctx context.Context, db *ent.Client, now time.Time) (policy.Request, error) {
	a := s.User
	var q policy.Request
	people, err := db.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(a.UserID)),
		hcmpersonbinding.BoundAtLTE(now), hcmpersonbinding.EndedAtIsNil()).Limit(2).All(ctx)
	if err != nil {
		return q, err
	}
	// 缺失或不唯一的自然人均不能办理。
	if len(people) != 1 || people[0].PersonKey == "" {
		return q, roles.ErrForbidden
	}
	// 按账套所在时区换算授权业务日。
	loc, err := s.personnelLocation(ctx, db)
	if err != nil {
		return q, err
	}
	return policy.Request{Tenant: int64(a.TenantID), Book: a.BookID, Member: int64(a.MembershipID),
		Actor: people[0].PersonKey, At: now.In(loc), Date: now.In(loc).Format(time.DateOnly)}, nil
}

// personnelLocation 账套由本次登录确认，不能使用客户端传入的账套或日期。
func (s SelfAccess) personnelLocation(ctx context.Context, db *ent.Client) (*time.Location, error) {
	a := s.User
	book, err := db.HcmBook.Query().Where(hcmbook.ID(a.BookID), hcmbook.TenantID(int64(a.TenantID))).Only(ctx)
	if err != nil {
		return nil, err
	}
	// 禁止用服务器本机时区替代缺失配置。
	if book.TimeZone == "" || book.TimeZone == "Local" {
		return nil, identity.ErrBookUnavailable
	}
	return time.LoadLocation(book.TimeZone)
}

// personnelProjection 输出按动作和受控对象去重的提示，不发布角色、人员或原始授权编号。
func personnelProjection(q policy.Request, cat scopecatalog.Catalog, check scopeproof.Inspection) (*api.PersonnelCapabilitiesReply, error) {
	visible := map[[2]string]time.Time{}
	items := personnelItems(cat)
	// 每行都必须独立完整命中，适用拒绝始终优先。
	for _, row := range check.Rows {
		it, ok := items[row.ItemID]
		if !ok || check.Denied(cat, it.ID, row.ObjectID) || !personnelCapability(q, it, row) {
			continue
		}
		key := [2]string{it.Action, row.ObjectID}
		if row.Until.After(visible[key]) {
			visible[key] = row.Until
		}
	}
	// 没有可用授权时返回统一拒绝。
	if len(visible) == 0 {
		return nil, roles.ErrForbidden
	}
	return personnelList(visible), nil
}

// personnelCapability 核对能力查询没有待核件，不能虚构准备人，也不能让目录提示替代实际核准。
func personnelCapability(q policy.Request, it scopecatalog.Item, row scopeproof.Row) bool {
	// 异动、离职的授权条件由发起表单定义，不属于普通名册查询。
	if axis := workAxis(it.Action); axis != "" {
		profile, err := scopecatalog.NormalizeProfile(it.Profile)
		return err == nil && workSubmitAllowed(workSubmit(q, axis), filePermit{item: it, row: row, profile: profile})
	}
	if it.Action != per.ConfigConfirm {
		return personnelAllowed(q, it, row)
	}
	// 单个门店的有效授权只在当前目录中展示。
	if !configObjectMatches(q, it, row) {
		return false
	}
	q.Action, q.Objects = it.Action, []string{row.ObjectID}
	return per.ConfigConfirmCapability(q, extendConfigGrant(policy.Grant{}, q, it, row))
}

// personnelAllowed 只使用已与菜单、角色上限、个人范围及核准目录匹配过的独立行。
func personnelAllowed(q policy.Request, it scopecatalog.Item, row scopeproof.Row) bool {
	profile, err := scopecatalog.NormalizeProfile(it.Profile)
	if err != nil || row.Group != "" {
		return false
	}
	// 通用能力不得把受工资组限制的行扩大为整个门店。
	q.Action = it.Action
	q.Objects = []string{row.ObjectID}
	g := policy.Grant{Tenant: q.Tenant, Book: row.BookID, Member: q.Member, From: q.At, Until: row.Until,
		First: row.First, Last: row.Last, Enabled: true, Menu: it.Resource, Action: it.Action, Flow: profile.Flow,
		Node: profile.Node, State: profile.States, Fields: profile.Fields, Ceiling: q.Objects, Objects: q.Objects}
	return per.Allows(q, []policy.Grant{g})
}

// personnelList 提供稳定次序，时间统一按 UTC 输出。
func personnelList(visible map[[2]string]time.Time) *api.PersonnelCapabilitiesReply {
	out := &api.PersonnelCapabilitiesReply{}
	// 对外仅保留有效期和目录标识。
	for k, end := range visible {
		out.Items = append(out.Items, &api.PersonnelCapability{Action: k[0], ObjectId: k[1], Until: end.UTC().Format(time.RFC3339Nano)})
	}
	// 同一动作内按目录对象稳定排序。
	sort.Slice(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Action != b.Action {
			return a.Action < b.Action
		}
		return a.ObjectId < b.ObjectId
	})
	return out
}

// personnelItems 仅索引人员模块的受控项目。
func personnelItems(cat scopecatalog.Catalog) map[string]scopecatalog.Item {
	items := map[string]scopecatalog.Item{}
	ids, actions := map[string]bool{}, map[string]bool{}
	// 标识跨模块唯一，人事动作在模块内唯一。不能用后一项覆盖已经查验过的行。
	for _, it := range cat.Items {
		if ids[it.ID] || it.Resource == "personnel" && actions[it.Action] {
			return nil
		}
		ids[it.ID] = true
		if it.Resource == "personnel" {
			items[it.ID], actions[it.Action] = it, true
		}
	}
	return items
}
