// 单独核实个人直授，复用同一受控事项及真实菜单关系，绝不创建影子角色。
package scopeproof

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/grantwindow"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/app/admin/service/internal/scopelimit"
	"time"
)

// loadDirect 个人权限严格限定当前绑定、企业、成员及授权窗口。
func (s *reader) loadDirect() error {
	k := s.k
	q := s.db.HcmDirectGrant.Query().Where(grantbasis.Allowed(grantbasis.Direct, k.At), hcmdirectgrant.TenantID(int64(k.TenantID)), hcmdirectgrant.UserID(int64(k.UserID)),
		hcmdirectgrant.MembershipID(int64(k.MembershipID)), hcmdirectgrant.BindingID(s.binding),
		hcmdirectgrant.ValidFromLTE(k.At), hcmdirectgrant.ValidUntilGT(k.At),
		hcmdirectgrant.Or(hcmdirectgrant.RevokedAtIsNil(), hcmdirectgrant.RevokedAtGT(k.At)))
	if k.BookID != 0 {
		q.Where(hcmdirectgrant.BookID(k.BookID))
	}
	rows, err := q.Order(ent.Asc(hcmdirectgrant.FieldID)).All(s.ctx)
	s.direct = rows
	return err
}

// limit 只校验授权原子的目录字段，不把个人授权当成角色修订保存。
func limit(d *ent.HcmDirectGrant) *ent.HcmGrant {
	return &ent.HcmGrant{ResourceCode: d.ResourceCode, ActionCode: d.ActionCode, Effect: d.Effect,
		FieldPolicy: d.FieldPolicy, FlowAction: d.FlowAction, NodeCode: d.NodeCode, StateSet: d.StateSet, Ceiling: d.Ceiling}
}

// directEnd 按账套业务日、当前身份和组织归属共同收紧失效时刻。
func (s *reader) directEnd(d *ent.HcmDirectGrant) (time.Time, bool) {
	if s.book.ID != d.BookID {
		return time.Time{}, false
	}
	t := &ent.HcmMemberScope{TenantID: d.TenantID, BookID: d.BookID, ScopeKind: d.ScopeKind, ScopeKey: d.ScopeKey, SourceVersion: d.SourceVersion, GroupKey: d.GroupKey,
		DateFrom: d.DateFrom, DateTo: d.DateTo, CreatedAt: d.CreatedAt, ValidFrom: d.ValidFrom}
	end, ok := s.businessDay(t)
	if !ok {
		return time.Time{}, false
	}
	end, ok = s.organizations.Until(t, d.CreatedAt, earliest(end, &s.end))
	if !ok {
		return time.Time{}, false
	}
	// 两个窗口独立核对，撤销可能早于预约起点。
	parts := []grantwindow.Span{{From: d.ValidFrom, Until: d.ValidUntil, RevokedAt: d.RevokedAt}, {From: d.ValidFrom, Until: end}}
	active, ok := grantwindow.Active(s.k.At, parts)
	return active.Until, ok
}

// combine 两种授权只合并拒绝，不在不同允许之间补齐权限。
func (s *reader) combine(r references, grants []*ent.HcmGrant) (map[int64]permission, error) {
	denies, err := denials(grants)
	if err != nil {
		return nil, err
	}
	for _, d := range s.direct {
		if _, ok := s.directEnd(d); d.Effect != "DENY" || !ok {
			continue
		}
		if err = denies.add(limit(d)); err != nil {
			return nil, err
		}
	}
	// 先建立所有拒绝，再分别核对每份授权。
	s.denied = denies
	for _, d := range s.direct {
		if row, ok := s.directRow(d, r); ok {
			s.personal = append(s.personal, row)
		}
	}
	return r.filter(grants, denies)
}

// directRow 从审核过的完整对象还原当前范围。
func (s *reader) directRow(d *ent.HcmDirectGrant, r references) (Row, bool) {
	until, ok := s.directEnd(d)
	if !ok || d.Effect != "ALLOW" || !d.MenuEnabled || d.SourceVersion != r.version {
		return Row{}, false
	}
	item, ok := r.items[action{d.ResourceCode, d.ActionCode}]
	if !ok || item.ID != d.ItemID || !scopelimit.MatchesProfile(limit(d), item.Profile) {
		return Row{}, false
	}
	// 平台菜单与权限必须仍旧有效，同一个授权行不能借用另一项的映射。
	link, ok := r.links[platform(item)]
	if !ok || link.PermissionID != d.PermissionID || link.MenuID != d.MenuID {
		return Row{}, false
	}
	o, ok := s.directObject(d, item)
	if !ok {
		return Row{}, false
	}
	return Row{BookID: d.BookID, DirectID: d.ID, RoleName: "个人直接授权", ItemID: item.ID, ItemName: item.Name,
		ObjectID: o.ID, ObjectName: o.Name, Kind: o.Kind, Key: o.Key, Group: o.Group, Until: until.UTC(), First: d.DateFrom.Format(time.DateOnly), Last: d.DateTo.Format(time.DateOnly)}, true
}

// directObject 单一完整叶级条件必须同时满足受控目录和原始授权上限。
func (s *reader) directObject(d *ent.HcmDirectGrant, item scopecatalog.Item) (scopecatalog.Object, bool) {
	v := scopelimit.Object{Kind: d.ScopeKind, Key: d.ScopeKey, Source: d.SourceVersion}
	if d.GroupKey != nil {
		v.Group = *d.GroupKey
	}
	g := limit(d)
	objects, err := scopelimit.Decode(g)
	if err != nil || len(objects) != 1 || objects[0] != v || s.denied.matches(g, v) {
		return scopecatalog.Object{}, false
	}
	// 叶级键必须同时属于核准目录中的同一对象。
	for _, o := range item.Objects {
		if o.ID == d.ObjectID && o.Kind == v.Kind && o.Key == v.Key && o.Group == v.Group {
			return o, true
		}
	}
	return scopecatalog.Object{}, false
}
